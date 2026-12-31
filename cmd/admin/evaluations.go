package main

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"sync"
	"time"

	"github.com/gin-gonic/gin"
)

type evaluationRunner struct {
	mu      sync.Mutex
	dir     string
	active  string
	cancel  context.CancelFunc
	failure string
}

func (m *evaluationRunner) history(c *gin.Context) {
	files, err := filepath.Glob(filepath.Join(m.dir, "*.json"))
	if err != nil {
		fail(c, err)
		return
	}
	reports := []evalReport{}
	for i := len(files) - 1; i >= 0 && len(reports) < 10; i-- {
		data, err := os.ReadFile(files[i])
		if err != nil {
			fail(c, err)
			return
		}
		var r evalReport
		if err := json.Unmarshal(data, &r); err != nil {
			fail(c, err)
			return
		}
		if r.Status == "running" {
			m.mu.Lock()
			if r.ID != m.active {
				r.Status = "failed"
				r.Error = "后台已重启，评测中断，请重新运行。"
			}
			m.mu.Unlock()
		}
		reports = append(reports, r)
	}
	version, err := strconv.ParseInt(c.DefaultQuery("version", "0"), 10, 64)
	if err != nil || version < 0 {
		bad(c, "无效的版本")
		return
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	result := gin.H{"reports": reports, "error": m.failure, "revision": evalRevision}
	for split, set := range evalSets {
		n := len(set)
		if version > 0 {
			labels, err := m.readLabels(version, split)
			if err != nil {
				fail(c, err)
				return
			}
			for i := range labels {
				if i >= len(set) {
					n++
				}
			}
		}
		result[split] = n
	}
	c.JSON(200, result)
}

func (m *evaluationRunner) stop(c *gin.Context) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.active == "" || m.active != c.Param("id") {
		c.JSON(409, gin.H{"error": "该任务已结束。"})
		return
	}
	m.cancel()
	c.JSON(202, gin.H{"id": m.active})
}

func (m *evaluationRunner) start(s server, c *gin.Context) {
	var req struct {
		Adaptive bool
		Version  int64
		Split    string
	}
	if c.ShouldBindJSON(&req) != nil || req.Version <= 0 || len(evalSets[req.Split]) == 0 {
		bad(c, "请选择正式版本和评测集")
		return
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.active != "" {
		c.JSON(409, gin.H{"error": "已有评测正在运行。"})
		return
	}
	ctx, cancel := context.WithTimeout(c.Request.Context(), 5*time.Second)
	defer cancel()
	products, err := s.evalProducts(ctx, req.Version)
	if err != nil {
		c.JSON(409, gin.H{"error": "无法读取正式版本，请确认商品和图谱已同步。"})
		return
	}
	snapshot, err := indexSnapshot(ctx, req.Version)
	if err != nil || !lightSnapshot.MatchString(snapshot) {
		c.JSON(409, gin.H{"error": "请先在发布管理中构建该版本的本地索引。"})
		return
	}
	if lightState().Running {
		c.JSON(409, gin.H{"error": "LightRAG 正在建图，请完成后再评测。"})
		return
	}
	now := time.Now()
	r := evalReport{Adaptive: req.Adaptive, ID: strconv.FormatInt(now.UnixNano(), 10), Started: now, Version: req.Version, Split: req.Split, Revision: evalRevision, Snapshot: snapshot, Status: "running"}
	if _, err = m.prepare(&r, products); err != nil {
		fail(c, err)
		return
	}
	// Unlabelled questions must never count as correct empty answers.
	r.Cases = slices.DeleteFunc(r.Cases, func(q evalCase) bool { return q.Pending })
	path := filepath.Join(m.dir, r.ID+".json")
	if err := saveJSON(path, r); err != nil {
		fail(c, err)
		return
	}
	job, stop := context.WithCancel(context.Background())
	m.active, m.cancel, m.failure = r.ID, stop, ""
	go m.run(job, s, path, r)
	c.JSON(http.StatusAccepted, gin.H{"id": r.ID})
}

func (m *evaluationRunner) run(ctx context.Context, s server, path string, r evalReport) {
	defer func() {
		m.mu.Lock()
		m.cancel()
		m.active, m.cancel = "", nil
		m.mu.Unlock()
	}()
	save := func() bool {
		r.ElapsedMS = time.Since(r.Started).Milliseconds()
		if err := saveJSON(path, r); err != nil {
			m.mu.Lock()
			m.failure = "评测报告写入失败，已停止任务，请检查本地目录。"
			m.mu.Unlock()
			return false
		}
		return true
	}
	for _, q := range r.Cases {
		status, answer := s.runRecommendation(ctx, recommendationRequest{Adaptive: r.Adaptive, Version: r.Version, Query: q.Query})
		if ctx.Err() != nil {
			r.Status = "cancelled"
			save()
			return
		}
		if status != 200 {
			r.Status = "failed"
			r.Error = fmt.Sprintf("第 %d 题未完成。%s", r.Done+1, answer.Error)
			save()
			return
		}
		if err := r.record(answer); err != nil {
			r.Status = "failed"
			r.Error = err.Error()
			save()
			return
		}
		if r.Done == len(r.Cases) {
			r.Status = "complete"
		}
		if !save() {
			return
		}
	}
}
