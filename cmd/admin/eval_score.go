package main

import (
	"fmt"
	"slices"
	"sort"
	"time"
)

type evalReport struct {
	Adaptive  bool              `json:"adaptive,omitempty"`
	ID        string            `json:"id"`
	Status    string            `json:"status"`
	Error     string            `json:"error,omitempty"`
	Started   time.Time         `json:"started"`
	Version   int64             `json:"version"`
	Snapshot  string            `json:"snapshot"`
	Revision  string            `json:"revision"`
	Split     string            `json:"split"`
	Done      int               `json:"done"`
	ElapsedMS int64             `json:"elapsedMs"`
	Cases     []evalCase        `json:"cases"`
	Metrics   []evalMetric      `json:"metrics"`
	Names     map[string]string `json:"names"`
}
type evalCase struct {
	Scene      *sceneSpec           `json:"scene,omitempty"`
	Steps      []recommendationStep `json:"steps,omitempty"`
	Routing    *routingDecision     `json:"routing,omitempty"`
	Source     string               `json:"source,omitempty"`
	Difficulty string               `json:"difficulty,omitempty"`
	Pending    bool                 `json:"pending,omitempty"`
	Note       string               `json:"note,omitempty"`
	ReviewedAt string               `json:"reviewedAt,omitempty"`
	Query      string               `json:"query"`
	Kind       string               `json:"kind"`
	Gold       []string             `json:"gold"`
	Results    []evalResult         `json:"results,omitempty"`
}
type evalResult struct {
	IDs     []string `json:"ids"`
	Matches int      `json:"matches"`
	MS      float64  `json:"ms"`
	Note    string   `json:"note,omitempty"`
}
type evalMetric struct {
	Name         string  `json:"name"`
	K            int     `json:"k"`
	Recall       float64 `json:"recall"`
	Hit          float64 `json:"hit"`
	P50          float64 `json:"p50"`
	P95          float64 `json:"p95"`
	Positive     int     `json:"positive"`
	EmptyCorrect int     `json:"emptyCorrect"`
	Violations   int     `json:"violations"`
	Notes        int     `json:"notes"`
}

func (r *evalReport) freeze(products []evalProduct) {
	r.Names = map[string]string{}
	for _, p := range products {
		r.Names[p.ID] = p.Name
	}
	for _, q := range evalSets[r.Split] {
		c := evalCase{Query: q.Query, Kind: q.Kind, Gold: []string{}}
		for _, p := range products {
			if q.matches(p) {
				c.Gold = append(c.Gold, p.ID)
			}
		}
		if q.Scene != nil {
			c.Scene = q.Scene.freeze(products)
		}
		r.Cases = append(r.Cases, c)
	}
	r.Metrics = []evalMetric{{Name: "Vector", K: 6}, {Name: "Hybrid", K: 6}, {Name: "KG-RAG", K: 6}, {Name: "LightRAG", K: 6}, {Name: "RRF", K: 6}, {Name: "最终推荐", K: 3}}
	if r.Adaptive {
		r.Metrics = []evalMetric{{Name: "Adaptive RAG", K: 3}}
	}
}

func (r *evalReport) record(answer recommendationAnswer) error {
	t := answer.Trace
	if answer.Version != r.Version || t.Snapshot != r.Snapshot {
		return fmt.Errorf("正式版本或索引快照已变化，已停止评测。")
	}
	if len(t.Recall) != 4 {
		return fmt.Errorf("召回记录不完整，已停止评测。")
	}
	c := &r.Cases[r.Done]
	results := make([]evalResult, len(r.Metrics))
	if r.Adaptive {
		if t.Routing == nil || len(t.Routing.Routes) == 0 {
			return fmt.Errorf("缺少自适应路由记录。")
		}
		c.Routing = t.Routing
		c.Steps = t.Steps
	} else {
		for i, route := range t.Recall {
			if route.Name != r.Metrics[i].Name {
				return fmt.Errorf("检索方式已变化，已停止评测。")
			}
			results[i].MS = route.MS
			results[i].Note = route.Message
			if route.Message == "" {
				results[i].IDs = route.topIDs(r.Metrics[i].K)
			}
		}
		for _, row := range t.Fusion[:min(len(t.Fusion), r.Metrics[4].K)] {
			results[4].IDs = append(results[4].IDs, row.ID)
		}
		for _, step := range t.Steps {
			results[4].MS += step.MS
			if step.Name == "RRF 融合" {
				break
			}
		}
	}
	final := &results[len(results)-1]
	final.MS = t.ServerMS
	for _, item := range answer.Items {
		final.IDs = append(final.IDs, item.ID)
	}
	for i := range results {
		x := &results[i]
		if x.IDs == nil {
			x.IDs = []string{}
		}
		for _, id := range x.IDs {
			if _, ok := r.Names[id]; !ok {
				return fmt.Errorf("命中商品不属于冻结版本。")
			}
			if slices.Contains(c.Gold, id) {
				x.Matches++
			}
		}
	}
	if c.Scene != nil {
		c.Scene.score(t, c.Gold, final.IDs)
	}
	c.Results = results
	r.Done++
	r.aggregate()
	return nil
}

// Linear interpolation follows the reference project's percentile convention.
func percentile(sorted []float64, p float64) float64 {
	if len(sorted) == 0 {
		return 0
	}
	pos := p * float64(len(sorted)-1)
	lo := int(pos)
	return sorted[lo] + (sorted[min(lo+1, len(sorted)-1)]-sorted[lo])*(pos-float64(lo))
}

func (r *evalReport) aggregate() {
	for i, prev := range r.Metrics {
		m := evalMetric{Name: prev.Name, K: prev.K}
		var samples []float64
		for _, c := range r.Cases[:r.Done] {
			x := c.Results[i]
			if x.Note != "" {
				m.Notes++
			} else {
				samples = append(samples, x.MS)
			}
			if len(c.Gold) > 0 {
				m.Positive++
				m.Recall += float64(x.Matches) / float64(len(c.Gold))
				if x.Matches > 0 {
					m.Hit++
				}
			} else if len(x.IDs) == 0 && x.Note == "" {
				m.EmptyCorrect++
			}
			if x.Matches < len(x.IDs) {
				m.Violations++
			}
		}
		if m.Positive > 0 {
			m.Recall /= float64(m.Positive)
			m.Hit /= float64(m.Positive)
		}
		sort.Float64s(samples)
		m.P50 = percentile(samples, .5)
		m.P95 = percentile(samples, .95)
		r.Metrics[i] = m
	}
}
