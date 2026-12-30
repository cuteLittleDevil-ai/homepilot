package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/gin-gonic/gin"
)

type evalReview struct {
	Query      string   `json:"query"`
	Gold       []string `json:"gold"`
	Note       string   `json:"note"`
	ReviewedAt string   `json:"reviewedAt"`
}

func (m *evaluationRunner) reviewPath(version int64, split string) string {
	return filepath.Join(m.dir, "reviews", fmt.Sprintf("%s-v%d-%s.json", evalRevision, version, split))
}

// Only human edits are stored here. Each report embeds its own copy of the
// labels, so a later review cannot change a past score.
func (m *evaluationRunner) prepare(r *evalReport, products []evalProduct) (map[int]evalReview, error) {
	r.freeze(products)
	labels := map[int]evalReview{}
	data, err := os.ReadFile(m.reviewPath(r.Version, r.Split))
	if errors.Is(err, os.ErrNotExist) {
		return labels, nil
	}
	if err != nil {
		return nil, err
	}
	if err = json.Unmarshal(data, &labels); err != nil || labels == nil {
		return nil, errors.New("invalid evaluation reviews")
	}
	for idx, v := range labels {
		if err := r.applyReview(idx, v); err != nil {
			return nil, err
		}
	}
	return labels, nil
}

func (r *evalReport) applyReview(index int, v evalReview) error {
	if index < 0 || index >= len(r.Cases) || v.Gold == nil || v.ReviewedAt == "" || strings.TrimSpace(v.Query) == "" || utf8.RuneCountInString(v.Query) > 200 || utf8.RuneCountInString(v.Note) > 500 {
		return errors.New("请填写有效问题和明确的答案，问题最多 200 字，备注最多 500 字。")
	}
	for i, id := range v.Gold {
		if _, ok := r.Names[id]; !ok || slices.Contains(v.Gold[:i], id) {
			return errors.New("商品不属于当前版本或有重复。")
		}
	}
	q := &r.Cases[index]
	q.Query, q.Gold, q.Note, q.ReviewedAt = v.Query, v.Gold, v.Note, v.ReviewedAt
	return nil
}

func (m *evaluationRunner) questions(s server, c *gin.Context) {
	version, err := strconv.ParseInt(c.Query("version"), 10, 64)
	split := c.Query("split")
	if err != nil || version <= 0 || len(evalSets[split]) == 0 {
		bad(c, "无效的评测版本或题集")
		return
	}
	products, err := s.evalProducts(c.Request.Context(), version)
	if err != nil {
		c.JSON(409, gin.H{"error": "无法读取已同步的正式商品。"})
		return
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	r := evalReport{Version: version, Split: split}
	labels, err := m.prepare(&r, products)
	if err != nil {
		fail(c, err)
		return
	}
	if c.Request.Method == "POST" {
		var req struct {
			evalReview
			Index    *int   `json:"index"`
			Revision string `json:"revision"`
			Empty    bool   `json:"empty"`
		}
		if c.ShouldBindJSON(&req) != nil || req.Index == nil || (len(req.Gold) == 0) != req.Empty {
			bad(c, "请选择商品，或明确标注为不推荐。")
			return
		}
		idx := *req.Index
		if req.Revision != evalRevision || labels[idx].ReviewedAt != req.ReviewedAt {
			c.JSON(409, gin.H{"error": "标注已更新，请刷新后重新核对。"})
			return
		}
		req.Query = strings.TrimSpace(req.Query)
		req.ReviewedAt = time.Now().UTC().Format(time.RFC3339Nano)
		if err := r.applyReview(idx, req.evalReview); err != nil {
			bad(c, err.Error())
			return
		}
		labels[idx] = req.evalReview
		if err := saveJSON(m.reviewPath(version, split), labels); err != nil {
			fail(c, err)
			return
		}
	}
	c.JSON(200, gin.H{"cases": r.Cases, "products": products, "revision": evalRevision, "rules": evalSets[split]})
}
