package main

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/cuteLittleDevil-ai/homepilot/internal/catalog"
	"github.com/cuteLittleDevil-ai/homepilot/internal/mishop"
	"github.com/gin-gonic/gin"
	"github.com/jackc/pgx/v5/pgxpool"
)

type scheduleConfig struct {
	Enabled   bool   `json:"enabled"`
	TimeOfDay string `json:"timeOfDay"`
	Limit     int    `json:"limit"`
	Keywords  string `json:"keywords,omitempty"`
	OCR       bool   `json:"ocr"`
}

type collectProgress struct {
	Products int `json:"products"`
	Variants int `json:"variants"`
}

type collectionRun struct {
	ID         string                   `json:"id"`
	Trigger    string                   `json:"trigger"`
	StartedAt  time.Time                `json:"startedAt"`
	FinishedAt *time.Time               `json:"finishedAt,omitempty"`
	Status     string                   `json:"status"`
	Error      string                   `json:"error,omitempty"`
	Progress   *collectProgress         `json:"progress,omitempty"`
	Report     *catalog.PriceSyncReport `json:"report,omitempty"`
}

var (
	timeOfDayRe       = regexp.MustCompile(`^([01][0-9]|2[0-3]):([0-5][0-9])$`)
	progressLineRe    = regexp.MustCompile(`product_id=\d+\s+variants=(\d+)`)
	errAlreadyRunning = errors.New("当前已有采集任务正在运行，请稍候")
)

func defaultScheduleConfig() scheduleConfig {
	return scheduleConfig{
		Enabled:   false,
		TimeOfDay: "03:00",
		Limit:     3,
	}
}

func (c scheduleConfig) validate() error {
	if !timeOfDayRe.MatchString(c.TimeOfDay) {
		return errors.New("执行时间格式需为 HH:MM（00:00 至 23:59）")
	}
	if c.Limit < 1 || c.Limit > 20 {
		return errors.New("每品类采集上限需在 1 至 20 之间")
	}
	if len(c.Keywords) > 300 || strings.ContainsAny(c.Keywords, "\r\n\t") {
		return errors.New("关键词长度不能超过 300 字符")
	}
	return nil
}

func (c scheduleConfig) nextRun(now time.Time) *time.Time {
	if !c.Enabled || c.validate() != nil {
		return nil
	}
	parts := strings.Split(c.TimeOfDay, ":")
	hour, _ := strconv.Atoi(parts[0])
	minute, _ := strconv.Atoi(parts[1])
	candidate := time.Date(now.Year(), now.Month(), now.Day(), hour, minute, 0, 0, now.Location())
	if !candidate.After(now) {
		candidate = candidate.AddDate(0, 0, 1)
	}
	return &candidate
}

type collectorScheduler struct {
	mu            sync.Mutex
	dir           string
	db            *pgxpool.Pool
	cfg           scheduleConfig
	runs          []collectionRun
	running       bool
	lastDailyDate string
}

func newScheduler(dir string, db *pgxpool.Pool) *collectorScheduler {
	if dir == "" {
		dir = mishop.DefaultDir
	}
	sc := &collectorScheduler{
		dir: dir,
		db:  db,
		cfg: defaultScheduleConfig(),
	}
	sc.loadLocked()
	return sc
}

func (sc *collectorScheduler) configPath() string { return filepath.Join(sc.dir, "schedule.json") }
func (sc *collectorScheduler) runsPath() string   { return filepath.Join(sc.dir, "runs.json") }

func (sc *collectorScheduler) loadLocked() {
	if raw, err := os.ReadFile(sc.configPath()); err == nil {
		var cfg scheduleConfig
		if json.Unmarshal(raw, &cfg) == nil && cfg.validate() == nil {
			sc.cfg = cfg
		}
	}
	if raw, err := os.ReadFile(sc.runsPath()); err == nil {
		var runs []collectionRun
		if json.Unmarshal(raw, &runs) == nil {
			// Mark interrupted runs from previous process as failed.
			for i := range runs {
				if runs[i].Status == "running" {
					runs[i].Status = "failed"
					runs[i].Error = "服务重启导致任务中断"
				}
				if runs[i].Trigger == "daily" && sc.lastDailyDate == "" {
					sc.lastDailyDate = runs[i].StartedAt.Local().Format("2006-01-02")
				}
			}
			sc.runs = runs
		}
	}
}

func (sc *collectorScheduler) saveJSON(path string, v any) error {
	if err := os.MkdirAll(sc.dir, 0700); err != nil {
		return err
	}
	data, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		return err
	}
	tmp, err := os.CreateTemp(sc.dir, ".tmp-*")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name())
	if _, err := tmp.Write(data); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	return os.Rename(tmp.Name(), path)
}

func (sc *collectorScheduler) state() map[string]any {
	sc.mu.Lock()
	defer sc.mu.Unlock()
	runs := sc.runs
	if runs == nil {
		runs = []collectionRun{}
	}
	return map[string]any{
		"config":  sc.cfg,
		"running": sc.running,
		"nextRun": sc.cfg.nextRun(time.Now()),
		"runs":    runs,
	}
}

func (sc *collectorScheduler) updateConfig(cfg scheduleConfig) error {
	cfg.Keywords = strings.TrimSpace(cfg.Keywords)
	if err := cfg.validate(); err != nil {
		return err
	}
	sc.mu.Lock()
	defer sc.mu.Unlock()
	if err := sc.saveJSON(sc.configPath(), cfg); err != nil {
		return err
	}
	sc.cfg = cfg
	return nil
}

func (sc *collectorScheduler) start(ctx context.Context) {
	ticker := time.NewTicker(30 * time.Second)
	go func() {
		defer ticker.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case now := <-ticker.C:
				sc.checkDaily(now)
			}
		}
	}()
}

func (sc *collectorScheduler) checkDaily(now time.Time) {
	sc.mu.Lock()
	if !sc.cfg.Enabled || sc.running {
		sc.mu.Unlock()
		return
	}
	today := now.Local().Format("2006-01-02")
	if sc.lastDailyDate == today {
		sc.mu.Unlock()
		return
	}
	parts := strings.Split(sc.cfg.TimeOfDay, ":")
	hour, _ := strconv.Atoi(parts[0])
	minute, _ := strconv.Atoi(parts[1])
	target := time.Date(now.Year(), now.Month(), now.Day(), hour, minute, 0, 0, now.Location())
	if now.Before(target) {
		sc.mu.Unlock()
		return
	}
	sc.lastDailyDate = today
	sc.mu.Unlock()
	if _, err := sc.trigger("daily"); err != nil {
		slog.Warn("跳过定时采集", "error", err)
	}
}

func (sc *collectorScheduler) trigger(kind string) (collectionRun, error) {
	sc.mu.Lock()
	if sc.running {
		sc.mu.Unlock()
		return collectionRun{}, errAlreadyRunning
	}
	sc.running = true
	cfg := sc.cfg
	now := time.Now()
	run := collectionRun{
		ID:        now.UTC().Format("20060102T150405Z"),
		Trigger:   kind,
		StartedAt: now,
		Status:    "running",
		Progress:  &collectProgress{},
	}
	sc.runs = append([]collectionRun{run}, sc.runs...)
	if len(sc.runs) > 30 {
		sc.runs = sc.runs[:30]
	}
	_ = sc.saveJSON(sc.runsPath(), sc.runs)
	sc.mu.Unlock()

	go sc.execute(run.ID, cfg)
	return run, nil
}

func findMiShopBinary() (string, error) {
	if exe, err := os.Executable(); err == nil {
		cand := filepath.Join(filepath.Dir(exe), "mi-shop")
		if info, err := os.Stat(cand); err == nil && !info.IsDir() {
			return cand, nil
		}
	}
	if info, err := os.Stat("bin/mi-shop"); err == nil && !info.IsDir() {
		return "bin/mi-shop", nil
	}
	return "", errors.New("未找到 bin/mi-shop，请先执行 make build")
}

func (sc *collectorScheduler) execute(runID string, cfg scheduleConfig) {
	timeout := 10 * time.Minute
	if cfg.OCR {
		// Full detail pages can require over a thousand rate-limited requests.
		timeout = time.Hour
	}
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()

	var report *catalog.PriceSyncReport
	var runErr error

	bin, err := findMiShopBinary()
	if err != nil {
		runErr = err
	} else {
		args := []string{"-out", sc.dir, "-limit", strconv.Itoa(cfg.Limit)}
		if cfg.Keywords != "" {
			args = append(args, "-keywords", cfg.Keywords)
		}
		if cfg.OCR {
			args = append(args, "-ocr")
		}
		cmd := exec.CommandContext(ctx, bin, args...)
		var stderr bytes.Buffer
		cmd.Stderr = &stderr
		stdout, pipeErr := cmd.StdoutPipe()
		if pipeErr != nil {
			runErr = fmt.Errorf("启动采集失败: %w", pipeErr)
		} else if startErr := cmd.Start(); startErr != nil {
			runErr = fmt.Errorf("启动采集失败: %w", startErr)
		} else {
			scanner := bufio.NewScanner(stdout)
			for scanner.Scan() {
				if m := progressLineRe.FindStringSubmatch(scanner.Text()); m != nil {
					variants, _ := strconv.Atoi(m[1])
					sc.mu.Lock()
					for i := range sc.runs {
						if sc.runs[i].ID == runID {
							if sc.runs[i].Progress == nil {
								sc.runs[i].Progress = &collectProgress{}
							}
							sc.runs[i].Progress.Products++
							sc.runs[i].Progress.Variants += variants
							break
						}
					}
					sc.mu.Unlock()
				}
			}
			err := cmd.Wait()
			if err != nil {
				msg := strings.TrimSpace(stderr.String())
				if len(msg) > 400 {
					msg = msg[len(msg)-400:]
				}
				if msg != "" {
					runErr = fmt.Errorf("采集失败: %s", msg)
				} else {
					runErr = fmt.Errorf("采集失败: %w", err)
				}
			} else {
				snap, err := readShop()
				if err != nil {
					runErr = fmt.Errorf("读取快照失败: %w", err)
				} else if sc.db == nil {
					runErr = errors.New("数据库未连接")
				} else {
					r, err := catalog.SyncShopPrices(ctx, sc.db, snap.Items)
					if err != nil {
						runErr = fmt.Errorf("同步价格变化失败: %w", err)
					} else {
						report = &r
					}
				}
			}
		}
	}

	finished := time.Now()
	sc.mu.Lock()
	defer sc.mu.Unlock()
	sc.running = false
	for i := range sc.runs {
		if sc.runs[i].ID == runID {
			sc.runs[i].FinishedAt = &finished
			if runErr != nil {
				sc.runs[i].Status = "failed"
				sc.runs[i].Error = runErr.Error()
			} else {
				sc.runs[i].Status = "succeeded"
				sc.runs[i].Report = report
			}
			break
		}
	}
	_ = sc.saveJSON(sc.runsPath(), sc.runs)
}

func (s server) getSchedule(c *gin.Context) {
	if s.sched == nil {
		c.JSON(200, newScheduler(mishop.DefaultDir, s.db).state())
		return
	}
	c.JSON(200, s.sched.state())
}

func (s server) saveSchedule(c *gin.Context) {
	var cfg scheduleConfig
	if c.ShouldBindJSON(&cfg) != nil {
		bad(c, "无效的采集配置")
		return
	}
	sched := s.sched
	if sched == nil {
		sched = newScheduler(mishop.DefaultDir, s.db)
	}
	if err := sched.updateConfig(cfg); err != nil {
		bad(c, err.Error())
		return
	}
	c.JSON(200, sched.state())
}

func (s server) runScheduleNow(c *gin.Context) {
	if s.sched == nil {
		fail(c, errors.New("调度器未初始化"))
		return
	}
	run, err := s.sched.trigger("manual")
	if errors.Is(err, errAlreadyRunning) {
		c.JSON(409, gin.H{"error": err.Error()})
		return
	}
	if err != nil {
		fail(c, err)
		return
	}
	c.JSON(202, gin.H{"run": run})
}
