package main

import (
	"bufio"
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"os/exec"
	"regexp"
	"strings"
	"sync"
	"time"

	"github.com/gin-gonic/gin"
)

type lightDetail struct {
	Operation string `json:"operation,omitempty"`
	Vectors   int    `json:"vectors"`
	Name      string `json:"name"`
	Chunks    int    `json:"chunks"`
	Extract   int    `json:"extract"`
	Summary   int    `json:"summary"`
	Ms        int    `json:"ms"`
	Reused    bool   `json:"reused"`
}

type lightEvent struct {
	Restored    int           `json:"restored"`
	Cached      int           `json:"cached"`
	Retries     int           `json:"retries"`
	Current     *lightDetail  `json:"current,omitempty"`
	Removed     int           `json:"removed"`
	Removals    int           `json:"removals"`
	Failure     string        `json:"failure,omitempty"`
	WorkerError string        `json:"workerError,omitempty"`
	Details     []lightDetail `json:"details,omitempty"`
	Reused      int           `json:"reused"`
	Vectors     int           `json:"vectors"`
	Phase       string        `json:"phase"`
	Done        int           `json:"done"`
	Calls       int           `json:"calls"`
	Nodes       int           `json:"nodes"`
	Edges       int           `json:"edges"`
}

type lightStatus struct {
	lightEvent
	started   time.Time
	ElapsedMs int64  `json:"elapsedMs"`
	Base      string `json:"base,omitempty"`
	Trial     bool   `json:"trial"`
	Snapshot  string `json:"snapshot"`
	Total     int    `json:"total"`
	Running   bool   `json:"running"`
	Error     string `json:"error,omitempty"`
}

var lightJob struct {
	sync.Mutex
	status  lightStatus
	updated time.Time
}

// Keep the job clock separate from per-product progress events.
func (s lightStatus) at(now time.Time) lightStatus {
	if s.Running && !s.started.IsZero() {
		s.ElapsedMs = max(0, now.Sub(s.started).Milliseconds())
	}
	return s
}

func lightState() lightStatus {
	lightJob.Lock()
	defer lightJob.Unlock()
	s := lightJob.status.at(time.Now())
	if s.Running && s.Current != nil {
		item := *s.Current
		item.Ms += int(time.Since(lightJob.updated).Milliseconds())
		s.Current = &item
	}
	return s
}

func lightProgress(c *gin.Context) { c.JSON(http.StatusOK, lightState()) }

// All build routes hold ragSlot through launch. The worker owns a copy of the same
// dataset and outlives the HTTP request, without holding the SQL transaction.
func startLight(snapshot string, products, versions json.RawMessage, trial bool, base string) {
	var rows []json.RawMessage
	json.Unmarshal(products, &rows)
	input, _ := json.Marshal(gin.H{"snapshot": snapshot, "products": products, "versions": versions, "trial": trial, "base": base})
	lightJob.Lock()
	lightJob.status = lightStatus{started: time.Now(), lightEvent: lightEvent{Phase: "prepare"}, Base: base, Trial: trial, Snapshot: snapshot, Total: len(rows), Running: true}
	lightJob.Unlock()
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 12*time.Hour)
		defer cancel()
		cmd := lightCommand(ctx, input)
		err := runLight(cmd, func(event lightEvent) {
			lightJob.Lock()
			if event.WorkerError != "" {
				lightJob.status.WorkerError = event.WorkerError
			} else {
				lightJob.status.lightEvent = event
				lightJob.updated = time.Now()
			}
			lightJob.Unlock()
		})
		lightJob.Lock()
		defer lightJob.Unlock()
		s := &lightJob.status
		*s = s.at(time.Now())
		s.Running = false
		if err != nil || s.Phase != "complete" || s.Done != s.Total {
			slog.Error("LightRAG worker failed", "removed", s.Removed, "removals", s.Removals, "failure", s.Failure, "workerError", s.WorkerError, "phase", s.Phase, "done", s.Done, "total", s.Total, "calls", s.Calls, "vectors", s.Vectors, "errorType", fmt.Sprintf("%T", err))
			s.Error = "建图未完成，请检查本地 BGE、LightRAG 环境与 DeepSeek 服务。已完成的商品可在同一快照重试时复用。"
			if base != "" {
				s.Error = "增量更新失败，原图谱已保留。请检查缓存、BGE 和 DeepSeek 服务后重新预览。重试可能产生费用。"
			}
			if s.Failure != "" {
				s.Error = "建图中断（" + s.Failure + "），请检查连接或服务状态。重试可能产生费用。"
			}
		} else if !trial {
			// The worker exits only after publishing versions.json or renaming the
			// incremental staging directory. Coalesce wakeups, never the snapshots.
			select {
			case lightPublished <- struct{}{}:
			default:
			}
		}
	}()
}

// Keep SDK logs and errors out of the API, including potentially sensitive text.
func runLight(cmd *exec.Cmd, update func(lightEvent)) error {
	out, err := cmd.StdoutPipe()
	if err != nil {
		return err
	}
	if err = cmd.Start(); err != nil {
		return err
	}
	scanner := bufio.NewScanner(out)
	for scanner.Scan() {
		raw, ok := strings.CutPrefix(scanner.Text(), "progress ")
		var event lightEvent
		if ok && json.Unmarshal([]byte(raw), &event) == nil {
			update(event)
		}
	}
	if scanner.Err() != nil {
		out.Close()
	}
	return cmd.Wait()
}

type lightHit struct {
	SKU   string `json:"sku"`
	Model string `json:"model"`
	ID    string `json:"id"`
	Name  string `json:"name"`
	URL   string `json:"url"`
	Text  string `json:"text"`
	Edges []struct {
		Source   string `json:"source"`
		Target   string `json:"target"`
		Keywords string `json:"keywords"`
	} `json:"edges"`
}

var lightSnapshot = regexp.MustCompile("^[a-f0-9]{64}$")

func (s server) compareLight(ctx context.Context, snapshot, query string, limit int, release int64) gin.H {
	if !lightSnapshot.MatchString(snapshot) {
		return gin.H{"message": "快照标识无效，已跳过 LightRAG。"}
	}
	if job := lightState(); job.Running && job.Snapshot == snapshot {
		return gin.H{"message": "当前快照正在建图，完成后请重新对比。"}
	}
	raw, err := os.ReadFile(".rag/light/" + snapshot + "/versions.json")
	if os.IsNotExist(err) {
		return gin.H{"message": "此快照尚未完成建图。可在「索引与图谱管理」预览增量构建，首次建图请选择全量构建。"}
	}
	var versions map[string]string
	if err != nil || json.Unmarshal(raw, &versions) != nil || len(versions) == 0 {
		return gin.H{"message": "无法读取 LightRAG 快照，请重新建图。"}
	}
	ctx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	input, _ := json.Marshal(gin.H{"query": query, "snapshot": snapshot, "topK": limit})
	cmd := lightCommand(ctx, input)
	output, err := cmd.Output()
	var hits []lightHit
	if err != nil || json.Unmarshal(output, &hits) != nil || hits == nil || len(hits) > limit {
		return gin.H{"message": "LightRAG 本地查询失败，请检查 BGE 和独立图谱。"}
	}
	if len(hits) == 0 {
		return gin.H{"message": "没有召回相关图谱证据。"}
	}
	ids := make([]string, len(hits))
	for i, h := range hits {
		ids[i] = h.ID
	}
	products, hashes, err := readVersionDataset(ctx, s.db, ids, release)
	var rows []ragProduct
	var current map[string]string
	if err != nil || json.Unmarshal(products, &rows) != nil || json.Unmarshal(hashes, &current) != nil || !matchLight(hits, rows, versions, current) {
		return gin.H{"message": "LightRAG 商品证据已变化或无法核验，请检查索引并重新建图。"}
	}
	return gin.H{"rows": hits}
}

func matchLight(hits []lightHit, products []ragProduct, versions, current map[string]string) bool {
	byID := map[string]ragProduct{}
	for _, p := range products {
		byID[p.ID] = p
	}
	for i, h := range hits {
		p, ok := byID[h.ID]
		if !ok || versions[h.ID] == "" || versions[h.ID] != current[h.ID] {
			return false
		}
		hits[i].Name = p.Name
		hits[i].SKU = p.SKU
		hits[i].Model = p.Model
		hits[i].URL = p.URL
		delete(byID, h.ID)
	}
	return true
}

func lightCommand(ctx context.Context, input []byte) *exec.Cmd {
	cmd := exec.CommandContext(ctx, ".rag/venv/bin/python", "-B", "rag/light_worker.py")
	cmd.Stdin = bytes.NewReader(input)
	cmd.Env = append(os.Environ(), "PYTHON_DOTENV_DISABLED=1")
	return cmd
}

func lightReady(c *gin.Context) bool {
	if lightState().Running {
		c.JSON(409, gin.H{"error": "LightRAG 正在建图，请等待完成"})
		return false
	}
	for _, file := range []string{".rag/venv/bin/python", "rag/light_worker.py", ".secrets/deepseek_api_key"} {
		if info, err := os.Stat(file); err != nil || !info.Mode().IsRegular() || info.Size() == 0 {
			c.JSON(503, gin.H{"error": "请先安装 LightRAG 并配置 DeepSeek 密钥"})
			return false
		}
	}
	return true
}

func (s server) lightCandidates(c *gin.Context) {
	var rows []struct {
		ID    string `json:"id"`
		Name  string `json:"name"`
		SKU   string `json:"sku"`
		Model string `json:"model"`
	}
	if err := s.db.QueryRow(c.Request.Context(), ragDataset, nil).Scan(&rows); err != nil {
		fail(c, err)
		return
	}
	c.JSON(200, rows)
}

func validTrialIDs(ids []string) bool {
	if len(ids) != 10 {
		return false
	}
	seen := map[string]bool{}
	for _, id := range ids {
		if strings.TrimSpace(id) == "" || seen[id] {
			return false
		}
		seen[id] = true
	}
	return true
}

// A trial never calls /index or updates the Neo4j preview.
func (s server) lightTrial(c *gin.Context) {
	var req struct {
		IDs []string `json:"ids"`
	}
	if c.ShouldBindJSON(&req) != nil || !validTrialIDs(req.IDs) {
		c.JSON(400, gin.H{"error": "请选择 10 款不同的商品"})
		return
	}
	select {
	case ragSlot <- struct{}{}:
		defer func() { <-ragSlot }()
	default:
		c.JSON(429, gin.H{"error": "索引服务忙，请稍后重试"})
		return
	}
	if !lightReady(c) {
		return
	}
	products, versions, err := readDataset(c.Request.Context(), s.db, req.IDs)
	if err != nil {
		fail(c, err)
		return
	}
	var selected map[string]string
	if json.Unmarshal(versions, &selected) != nil || len(selected) != 10 {
		c.JSON(409, gin.H{"error": "可用商品已变化，请重新选择"})
		return
	}
	for _, id := range req.IDs {
		if selected[id] == "" {
			c.JSON(409, gin.H{"error": "商品已变化，请重新选择"})
			return
		}
	}
	snapshot := fmt.Sprintf("%x", sha256.Sum256(versions))
	startLight(snapshot, products, versions, true, "")
	c.JSON(202, lightState())
}

// Recompute the preview on confirmation so a new review cannot silently
// increase the set of products sent for extraction.
func (s server) lightIncremental(c *gin.Context) {
	release, ok := requestedRelease(c)
	if !ok {
		return
	}
	mode := c.DefaultQuery("mode", "incremental")
	if mode != "incremental" && (release == 0 || (mode != "auto" && mode != "full")) {
		bad(c, "无效的建图方式")
		return
	}
	var req struct{ Signature string }
	start := c.Request.Method == http.MethodPost
	if start && (c.ShouldBindJSON(&req) != nil || !lightSnapshot.MatchString(req.Signature)) {
		bad(c, "请先预览建图方案")
		return
	}
	select {
	case ragSlot <- struct{}{}:
		defer func() { <-ragSlot }()
	default:
		c.JSON(429, gin.H{"error": "索引服务忙，请稍后重试"})
		return
	}
	if start && !lightReady(c) {
		return
	}
	ctx := c.Request.Context()
	products, versions, err := readVersionDataset(ctx, s.db, nil, release)
	if err != nil {
		fail(c, err)
		return
	}
	if release > 0 && string(products) == "[]" {
		c.JSON(409, gin.H{"error": "正式版本不存在或尚未同步图谱"})
		return
	}
	input, _ := json.Marshal(gin.H{"products": products, "versions": versions, "mode": mode})
	cmd := exec.CommandContext(ctx, ".rag/venv/bin/python", "-B", "rag/light_delta.py")
	cmd.Stdin = bytes.NewReader(input)
	raw, err := cmd.Output()
	var plan struct {
		Snapshot, Base, Signature, Message string
		Full                               bool
	}
	if err != nil || json.Unmarshal(raw, &plan) != nil {
		c.JSON(503, gin.H{"error": "无法读取图谱差异，请检查本地 LightRAG 环境"})
		return
	}
	if plan.Message != "" {
		if start {
			c.JSON(409, gin.H{"error": plan.Message})
		} else {
			c.JSON(200, gin.H{"message": plan.Message})
		}
		return
	}
	validBase := lightSnapshot.MatchString(plan.Base) && !plan.Full && mode != "full"
	validFull := plan.Full && mode != "incremental" && plan.Base == "" && release > 0
	if (!validBase && !validFull) || !lightSnapshot.MatchString(plan.Signature) || !lightSnapshot.MatchString(plan.Snapshot) || (start && plan.Signature != req.Signature) {
		c.JSON(409, gin.H{"error": "快照或商品已变化，请重新预览"})
		return
	}
	snapshot, err := indexSnapshot(ctx, release)
	if err != nil {
		c.JSON(503, gin.H{"error": "无法读取当前索引"})
		return
	}
	if snapshot != plan.Snapshot {
		c.JSON(409, gin.H{"error": "本地索引与商品资料不一致，请等待同步或仅构建本地索引后重试"})
		return
	}
	if !start {
		c.Data(200, "application/json", raw)
		return
	}
	startLight(plan.Snapshot, products, versions, false, plan.Base)
	c.JSON(202, lightState())
}

func indexSnapshot(ctx context.Context, release int64) (string, error) {
	request, _ := http.NewRequestWithContext(ctx, http.MethodGet, fmt.Sprintf("%s/index?release=%d", ragURL, release), nil)
	resp, err := ragHTTP.Do(request)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	var state struct {
		Release int64
		Index   struct{ Snapshot string }
	}
	if resp.StatusCode != 200 || json.NewDecoder(resp.Body).Decode(&state) != nil || state.Release != release {
		return "", fmt.Errorf("invalid index for V%d", release)
	}
	return state.Index.Snapshot, nil
}
