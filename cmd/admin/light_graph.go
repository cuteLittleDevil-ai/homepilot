package main

import (
	"crypto/sha256"
	"encoding/json"
	"encoding/xml"
	"errors"
	"maps"
	"math"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/gin-gonic/gin"
)

// GraphML key IDs are assigned by the exporter and can change between builds.
type graphValue struct {
	Key  string `xml:"key,attr"`
	Text string `xml:",chardata"`
}
type graphRecord struct {
	ID     string       `xml:"id,attr"`
	Source string       `xml:"source,attr"`
	Target string       `xml:"target,attr"`
	Data   []graphValue `xml:"data"`
}
type lightRecord struct {
	ID          string   `json:"id,omitempty"`
	Source      string   `json:"source,omitempty"`
	Target      string   `json:"target,omitempty"`
	Kind        string   `json:"kind,omitempty"`
	Description string   `json:"description"`
	Chunks      []string `json:"chunks"`
	Weight      float64  `json:"-"`
}
type lightSource struct {
	Name string `json:"name"`
	URL  string `json:"url"`
	Text string `json:"text"`
}
type lightView struct {
	digest  [32]byte
	Nodes   []lightRecord          `json:"nodes"`
	Edges   []lightRecord          `json:"edges"`
	Sources map[string]lightSource `json:"sources"`
}

func readLightView(dir string, products []ragProduct) (lightView, error) {
	var view lightView
	var doc struct {
		Keys []struct {
			ID   string `xml:"id,attr"`
			Name string `xml:"attr.name,attr"`
		} `xml:"key"`
		Nodes []graphRecord `xml:"graph>node"`
		Edges []graphRecord `xml:"graph>edge"`
	}
	raw, err := os.ReadFile(filepath.Join(dir, "graph_chunk_entity_relation.graphml"))
	if err != nil {
		return view, err
	}
	view.digest = sha256.Sum256(raw)
	if err = xml.Unmarshal(raw, &doc); err != nil {
		return view, err
	}
	keys := map[string]string{}
	for _, k := range doc.Keys {
		keys[k.ID] = k.Name
	}
	raw, err = os.ReadFile(filepath.Join(dir, "kv_store_text_chunks.json"))
	if err != nil {
		return view, err
	}
	var chunks map[string]struct {
		Doc     string `json:"full_doc_id"`
		Path    string `json:"file_path"`
		Content string `json:"content"`
	}
	if err = json.Unmarshal(raw, &chunks); err != nil {
		return view, err
	}
	byID := map[string]ragProduct{}
	for _, p := range products {
		byID[p.ID] = p
	}
	view.Sources = map[string]lightSource{}
	decode := func(r graphRecord) (lightRecord, error) {
		item := lightRecord{ID: r.ID, Source: r.Source, Target: r.Target, Chunks: []string{}}
		for _, v := range r.Data {
			switch keys[v.Key] {
			case "entity_type", "keywords":
				item.Kind = strings.ReplaceAll(v.Text, "<SEP>", "、")
			case "weight":
				weight, err := strconv.ParseFloat(v.Text, 64)
				if err != nil || math.IsInf(weight, 0) || math.IsNaN(weight) {
					return item, errors.New("invalid graph weight")
				}
				item.Weight = weight
			case "description":
				item.Description = strings.ReplaceAll(v.Text, "<SEP>", "\n")
			case "source_id":
				for _, id := range strings.Split(v.Text, "<SEP>") {
					if id == "" {
						continue
					}
					chunk := chunks[id]
					p, ok := byID[chunk.Doc]
					if !ok || chunk.Doc != chunk.Path || chunk.Content == "" {
						return item, errors.New("invalid chunk reference")
					}
					view.Sources[id] = lightSource{p.Name, p.URL, chunk.Content}
					item.Chunks = append(item.Chunks, id)
				}
			}
		}
		return item, nil
	}
	ids := map[string]bool{}
	if len(doc.Nodes) == 0 {
		return view, errors.New("empty graph")
	}
	for _, r := range doc.Nodes {
		if r.ID == "" || ids[r.ID] {
			return view, errors.New("invalid entity")
		}
		ids[r.ID] = true
		item, err := decode(r)
		if err != nil {
			return view, err
		}
		view.Nodes = append(view.Nodes, item)
	}
	view.Edges = []lightRecord{}
	for _, r := range doc.Edges {
		if !ids[r.Source] || !ids[r.Target] {
			return view, errors.New("invalid edge")
		}
		item, err := decode(r)
		if err != nil {
			return view, err
		}
		view.Edges = append(view.Edges, item)
	}
	return view, nil
}

func (s server) lightGraph(c *gin.Context) {
	snapshot := c.Query("snapshot")
	if !lightSnapshot.MatchString(snapshot) {
		c.JSON(400, gin.H{"error": "无效的图谱快照"})
		return
	}
	if job := lightState(); job.Running && job.Snapshot == snapshot {
		c.JSON(409, gin.H{"error": "当前快照正在建图，请完成后刷新。"})
		return
	}
	dir := filepath.Join(".rag/light", snapshot)
	raw, err := os.ReadFile(filepath.Join(dir, "versions.json"))
	var versions, current map[string]string
	if err != nil || json.Unmarshal(raw, &versions) != nil || len(versions) == 0 {
		c.JSON(404, gin.H{"error": "当前快照没有完整的 LightRAG 图谱，请在 RAG 实验室查看建图状态。"})
		return
	}
	data, hashes, err := readDataset(c.Request.Context(), s.db, nil)
	if err != nil {
		fail(c, err)
		return
	}
	var products []ragProduct
	if json.Unmarshal(hashes, &current) != nil || !maps.Equal(current, versions) || json.Unmarshal(data, &products) != nil {
		c.JSON(409, gin.H{"error": "商品或证据版本已变化，请在 RAG 实验室核对快照。"})
		return
	}
	view, err := readLightView(dir, products)
	if err != nil {
		c.JSON(500, gin.H{"error": "无法核对图谱或原文片段，请检查本地 LightRAG 文件。"})
		return
	}
	c.JSON(200, view)
}
