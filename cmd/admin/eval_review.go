package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"maps"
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
	Source     string   `json:"source,omitempty"`
	Kind       string   `json:"kind,omitempty"`
	Difficulty string   `json:"difficulty,omitempty"`
	Pending    bool     `json:"pending,omitempty"`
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
	labels, err := m.readLabels(r.Version, r.Split)
	if err != nil {
		return nil, err
	}
	// Custom questions are appended after the built-ins. Their indices are stable.
	for _, idx := range slices.Sorted(maps.Keys(labels)) {
		if err := r.applyReview(idx, labels[idx]); err != nil {
			return nil, err
		}
	}
	return labels, nil
}

func (m *evaluationRunner) readLabels(version int64, split string) (map[int]evalReview, error) {
	labels := map[int]evalReview{}
	data, err := os.ReadFile(m.reviewPath(version, split))
	if errors.Is(err, os.ErrNotExist) {
		return labels, nil
	}
	if err != nil {
		return nil, err
	}
	if err = json.Unmarshal(data, &labels); err != nil || labels == nil {
		return nil, errors.New("invalid evaluation reviews")
	}
	return labels, nil
}

func (r *evalReport) applyReview(index int, v evalReview) error {
	if index < 0 || index > len(r.Cases) || v.Gold == nil || (!v.Pending && v.ReviewedAt == "") || strings.TrimSpace(v.Query) == "" || utf8.RuneCountInString(v.Query) > 200 || utf8.RuneCountInString(v.Note) > 500 {
		return errors.New("请填写有效问题和明确的答案，问题最多 200 字，备注最多 500 字。")
	}
	for i, id := range v.Gold {
		if _, ok := r.Names[id]; !ok || slices.Contains(v.Gold[:i], id) {
			return errors.New("商品不属于当前版本或有重复。")
		}
	}
	if r.Split == "scene" {
		if index >= len(evalSets[r.Split]) || v.Query != evalSets[r.Split][index].Query {
			return errors.New("场景题的题干与核验条件绑定，请仅调整候选商品和审核依据。")
		}
		for _, id := range v.Gold {
			if !slices.ContainsFunc(r.Cases[index].Scene.Roles, func(role sceneRole) bool { return slices.Contains(role.IDs, id) }) {
				return errors.New("场景候选必须至少满足一项设备能力。")
			}
		}
	}
	if index >= len(evalSets[r.Split]) {
		if !slices.Contains([]string{"manual", "ask"}, v.Source) || strings.TrimSpace(v.Kind) == "" || utf8.RuneCountInString(v.Kind) > 20 || !slices.Contains([]string{"简单", "中等", "困难"}, v.Difficulty) {
			return errors.New("请填写有效的来源、分类和难度。")
		}
		if v.Pending && (len(v.Gold) > 0 || v.ReviewedAt != "") {
			return errors.New("待补答案的题目不能包含已审答案。")
		}
		if index == len(r.Cases) {
			r.Cases = append(r.Cases, evalCase{})
		}
		r.Cases[index].Kind = v.Kind
		r.Cases[index].Source = v.Source
		r.Cases[index].Difficulty = v.Difficulty
		r.Cases[index].Pending = v.Pending
	} else if v.Pending || v.Source != "" {
		return errors.New("内置题不可更改来源或移除标注。")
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
			Create   bool   `json:"create"`
			Index    *int   `json:"index"`
			Revision string `json:"revision"`
			Empty    bool   `json:"empty"`
		}
		if c.ShouldBindJSON(&req) != nil || req.Create == (req.Index != nil) || req.Pending && (!req.Create || req.Empty) || (len(req.Gold) == 0) != (req.Empty || req.Pending) {
			bad(c, "请选择商品，或明确标注为不推荐。")
			return
		}
		idx := len(r.Cases)
		if !req.Create {
			idx = *req.Index
			if idx < 0 || idx >= len(r.Cases) {
				bad(c, "题号无效。")
				return
			}
			req.Source = r.Cases[idx].Source
		}
		if req.Revision != evalRevision || labels[idx].ReviewedAt != req.ReviewedAt {
			c.JSON(409, gin.H{"error": "标注已更新，请刷新后重新核对。"})
			return
		}
		req.Query = strings.TrimSpace(req.Query)
		for i, q := range r.Cases {
			if i != idx && strings.EqualFold(strings.Join(strings.Fields(q.Query), " "), strings.Join(strings.Fields(req.Query), " ")) {
				c.JSON(409, gin.H{"error": fmt.Sprintf("当前题集的第 %d 题已使用这个问题，请直接审核原题。", i+1)})
				return
			}
		}
		if !req.Pending {
			req.ReviewedAt = time.Now().UTC().Format(time.RFC3339Nano)
		}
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
