package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"maps"
	"net/http"
	"os"
	"regexp"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/cuteLittleDevil-ai/homepilot/internal/catalog"
	"github.com/gin-gonic/gin"
)

// One SELECT gives both retrievers the same snapshot, including the approved
// binding even when a device has no eligible capability declarations.
const ragDataset = `with linked_specs as materialized (
 select distinct on (d.payload->>'model') d.payload->>'model' as model,d.batch_id
 from catalog.collection_items d
 where d.item_kind='device' and d.review_status in ('pending','approved')
 and exists(select 1 from catalog.collection_items c where c.batch_id=d.batch_id and c.item_kind='capability')
 order by d.payload->>'model',(d.payload->>'version')::int desc,(d.payload->>'ts')::bigint desc,d.captured_at desc,d.batch_id
), products as (
 select p.batch_id, p.payload->>'Name' as name, p.payload->>'SKU' as sku,
 coalesce(a.payload->>'model',p.payload->'Quote'->>'goodsId') as model, p.source_url, s.batch_id as spec_batch, p.payload->'Quote' as quote,
 json_build_object('mode',case when a.batch_id is null then 'none' when a.payload->>'manual'='true' then 'manual' else 'auto' end,'source',a.source_url,'pending',p.review_status='pending') as association
 from catalog.collection_items p left join catalog.collection_items a on a.batch_id=p.batch_id and a.item_kind='auto_model' and a.review_status='pending'
 left join linked_specs s on s.model=a.payload->>'model'
 where ($1::text[] is null or p.batch_id=any($1)) and p.item_kind='shop_product' and (p.review_status='pending' or (p.review_status='approved' and p.payload->>'Confirmed'='true'))
 and not exists(select 1 from catalog.collection_items l where l.batch_id=p.batch_id and l.item_kind='shop_link' and l.review_status='approved')
 union all
 select b.batch_id,b.payload->>'Name',b.payload->>'SKU',d.payload->>'model',b.source_url,b.batch_id,
 (select p.payload->'Quote' from catalog.collection_items l join catalog.collection_items p using(batch_id)
  where l.item_kind='shop_link' and l.review_status='approved' and l.payload->>'Batch'=b.batch_id
  and p.item_kind='shop_product' and p.review_status='approved' and p.payload->>'Confirmed'='true'
  and p.source_url=b.source_url),null::json
 from catalog.collection_items b join catalog.collection_items d using(batch_id)
 where ($1::text[] is null or b.batch_id=any($1)) and b.item_kind='binding' and b.review_status='approved' and b.payload->>'Confirmed'='true'
 and d.item_kind='device' and d.review_status='approved' and b.item_key='cn/'||d.item_key
), evidence as (
select p.batch_id, json_build_object(
 'id',p.batch_id,'name',p.name,'sku',p.sku,'model',p.model,'url',p.source_url,
 'association',p.association,'shopDigest',p.quote->>'sha256','goodsId',p.quote->'goodsId',
 'members',coalesce((select json_agg(json_build_object(
 'key',c.item_key,'code',split_part(c.payload->>'type',':',4),
 'service',split_part(c.payload->>'service',':',4),'kind',c.payload->>'memberKind',
 'url',c.source_url) order by c.item_key)
 from catalog.collection_items c where c.batch_id=p.spec_batch
 and c.item_kind='capability' and (c.review_status='approved' or (p.association is not null and c.review_status='pending')) and c.payload->>'kind'='DECLARES'),'[]')
) as doc from products p)
select coalesce(json_agg(doc order by batch_id),'[]') from evidence`

const ragURL = "http://127.0.0.1:8000"

// Full OCR batches can take longer than interactive searches on CPU.
const ragBuildTimeout = 3 * time.Minute

var ragHTTP = &http.Client{
	Timeout:       200 * time.Second,
	CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
}

var ragBuildHTTP = &http.Client{Timeout: ragBuildTimeout, CheckRedirect: ragHTTP.CheckRedirect}

func logRAGStartup() {
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	req, _ := http.NewRequestWithContext(ctx, http.MethodGet, ragURL+"/status", nil)
	resp, err := ragHTTP.Do(req)
	if err != nil {
		slog.Warn("BGE 尚未就绪，检索暂不可用", "service", ragURL)
		return
	}
	defer resp.Body.Close()
	var status struct {
		Model                                   string
		BGEDeltaMB, WeightsMB, RSSMB, StartupMs float64
	}
	if resp.StatusCode != http.StatusOK || json.NewDecoder(io.LimitReader(resp.Body, 65536)).Decode(&status) != nil || status.Model == "" {
		slog.Warn("无法读取 BGE 启动信息", "status", resp.StatusCode)
		return
	}
	slog.Info("BGE 模型已就绪", "model", status.Model, "load_and_warmup_rss_delta_MB", status.BGEDeltaMB,
		"weights_MB", status.WeightsMB, "process_rss_MB", status.RSSMB, "startup_ms", status.StartupMs)
}

func callRAG(ctx context.Context, client *http.Client, path string, input []byte) (map[string]json.RawMessage, int) {
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, ragURL+path, bytes.NewReader(input))
	if err != nil {
		return nil, http.StatusInternalServerError
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-HomePilot", "admin")
	resp, err := client.Do(req)
	if err != nil {
		if ctx.Err() != nil || errors.Is(err, context.DeadlineExceeded) {
			return nil, http.StatusGatewayTimeout
		}
		slog.Warn("检索服务不可用", "errorType", fmt.Sprintf("%T", err))
		return nil, http.StatusServiceUnavailable
	}
	defer resp.Body.Close()
	if resp.StatusCode == http.StatusTooManyRequests || resp.StatusCode == http.StatusConflict {
		return nil, resp.StatusCode
	}
	var result map[string]json.RawMessage
	if resp.StatusCode != http.StatusOK || json.NewDecoder(io.LimitReader(resp.Body, 8<<20)).Decode(&result) != nil || result["stages"] == nil || result["startup"] == nil {
		slog.Error("检索服务响应异常", "status", resp.StatusCode)
		return nil, http.StatusBadGateway
	}
	return result, http.StatusOK
}

var ragSlot = make(chan struct{}, 1)

func (s server) buildRAG(c *gin.Context)   { s.runRAG(c, "/index") }
func (s server) compareRAG(c *gin.Context) { s.runRAG(c, "/search") }

func (s server) runRAG(c *gin.Context, path string) {
	started := time.Now()
	var req struct {
		Light        bool   `json:"light"`
		GraphVersion int64  `json:"graphVersion"`
		Query        string `json:"query"`
		TopK         int    `json:"topK"`
	}
	if path == "/search" && (c.ShouldBindJSON(&req) != nil || strings.TrimSpace(req.Query) == "" || utf8.RuneCountInString(req.Query) > 200 || req.TopK < 1 || req.TopK > 10) {
		c.JSON(400, gin.H{"error": "请输入 1 至 200 字的问题，Top K 范围为 1 至 10"})
		return
	}
	if req.GraphVersion < 0 {
		bad(c, "请选择采集预览或已同步的发布版本")
		return
	}
	select {
	case ragSlot <- struct{}{}:
		defer func() { <-ragSlot }()
	default:
		c.JSON(429, gin.H{"error": "本地模型正在检索，请稍后重试"})
		return
	}
	if path == "/index" && c.Request.ContentLength != 0 {
		if c.ShouldBindJSON(&req) != nil || req.GraphVersion < 0 {
			bad(c, "索引构建参数无效")
			return
		}
		if req.Light && !lightReady(c) {
			return
		}
	}
	ctx := c.Request.Context()
	var sqlTime time.Duration
	var products, versions json.RawMessage
	req.Query = strings.TrimSpace(req.Query)
	if req.GraphVersion > 0 {
		var ready bool
		if err := s.db.QueryRow(ctx, "select exists(select 1 from catalog.catalog_versions where release_id=$1 and graph_status='ready')", req.GraphVersion).Scan(&ready); err != nil {
			fail(c, err)
			return
		}
		if !ready {
			c.JSON(409, gin.H{"error": "所选发布版本不存在或图谱未同步，请刷新后重选"})
			return
		}
	}
	input, err := json.Marshal(gin.H{"release": req.GraphVersion, "query": req.Query, "topK": req.TopK})
	if path == "/index" {
		sqlStart := time.Now()
		tx, beginErr := s.db.Begin(ctx)
		if beginErr != nil {
			fail(c, beginErr)
			return
		}
		defer tx.Rollback(context.Background())
		if locked, err := lockIndex(ctx, tx); err != nil {
			fail(c, err)
			return
		} else if !locked {
			c.JSON(429, gin.H{"error": "索引正在同步，请稍后重试"})
			return
		}
		if products, versions, err = readVersionDataset(ctx, tx, nil, req.GraphVersion); err != nil {
			fail(c, err)
			return
		}
		sqlTime = time.Since(sqlStart)
		if string(products) == "[]" {
			c.JSON(422, gin.H{"error": "暂无商品，请先采集商品"})
			return
		}
		input, err = json.Marshal(gin.H{"release": req.GraphVersion, "products": products, "versions": versions})
	}
	if err != nil {
		fail(c, err)
		return
	}
	searchStart := time.Now()
	client := ragHTTP
	if path == "/index" {
		client = ragBuildHTTP
	}
	response, status := callRAG(ctx, client, path, input)
	searchTime := time.Since(searchStart)
	if status != http.StatusOK {
		message := "检索服务不可用，请检查 Docker 中的 rag 和 qdrant 服务"
		switch status {
		case http.StatusTooManyRequests:
			message = "本地模型正在检索，请稍后重试"
		case http.StatusConflict:
			message = "所选数据源的索引未就绪，请在「索引与图谱管理」中点击「仅构建本地索引」"
		case http.StatusGatewayTimeout:
			message = "检索超时，请稍后重试"
		}
		c.JSON(status, gin.H{"error": message})
		return
	}
	var indexedRelease int64
	if req.GraphVersion > 0 && (json.Unmarshal(response["release"], &indexedRelease) != nil || indexedRelease != req.GraphVersion) {
		c.JSON(502, gin.H{"error": "检索服务未返回所选正式版本，请更新服务"})
		return
	}
	graphStart := time.Now()
	trace := graphTrace{Status: "ok", since: graphStart, phase: "prepare"}
	var snapshot string
	json.Unmarshal(response["snapshot"], &snapshot)
	version, graphErr := catalog.PreviewVersion(snapshot)
	if req.GraphVersion > 0 {
		version, graphErr = req.GraphVersion, nil
	}
	graph := gin.H{"version": fmt.Sprint(version)}
	var expected map[string]string
	if path == "/index" {
		if version < 0 && graphErr == nil {
			graphErr = catalog.BuildRAGGraph(ctx, version, snapshot, products, versions)
		}
	} else {
		expected, err = hitVersions(response, req.TopK)
		if err != nil {
			c.JSON(502, gin.H{"error": "检索结果缺少有效证据"})
			return
		}
		var codes []string
		json.Unmarshal(response["capabilities"], &codes)
		trace.Codes = len(codes)
		route, model := graphRoute(req.Query, codes)
		trace.Route = route
		graph["model"] = model
		if route == "skip" || route == "multiple" {
			trace.Status = "skipped"
			graph["message"] = "未识别到型号或已知能力，可尝试「xiaomi.switch.pro3」或「双击」。"
			if route == "multiple" {
				graph["message"] = "请一次指定一个起始型号。"
			}
		} else if graphErr == nil {
			var hits []struct{ Doc struct{ ID string } }
			if version < 0 {
				json.Unmarshal(response["hybrid"], &hits)
			}
			ids := make([]string, len(hits))
			for i, h := range hits {
				ids[i] = h.Doc.ID
			}
			trace.Hybrid = len(ids)
			rows, e := catalog.CapabilityPaths(ctx, version, snapshot, catalog.GraphQuery{Route: route, Model: model, Codes: codes, Hybrid: ids, Limit: req.TopK}, trace.begin)
			trace.begin("merge")
			graphErr = e
			if e == nil {
				trace.Products = len(rows)
				for _, row := range rows {
					edges, _ := row["edges"].([]any)
					trace.Edges += len(edges)
					if version > 0 {
						// Published evidence belongs to the immutable release, not readDataset.
						continue
					}
					if row["hybridRank"] == nil {
						trace.Added++
					}
					valid := addGraphVersion(expected, row)
					for _, raw := range edges {
						edge, _ := raw.(map[string]any)
						if route == "related" {
							src, _ := edge["source"].(map[string]any)
							valid = valid && addGraphVersion(expected, src)
						}
					}
					if !valid {
						c.JSON(409, gin.H{"error": "图谱与索引证据不一致，请重新构建索引"})
						return
					}
				}
				graph["rows"] = rows
				if len(rows) == 0 {
					trace.Status = "empty"
					graph["message"] = "此快照没有匹配的能力声明。"
					if model != "" {
						graph["message"] = "当前快照未找到该型号。"
					}
					if route == "related" {
						graph["message"] = "未找到起始型号或没有其他型号共享所查能力。"
					}
				}
			}
		}
	}
	if errors.Is(graphErr, catalog.ErrPreviewMissing) {
		trace.Status = "missing"
		graph["message"] = "当前快照尚未建图，请等待自动同步后重新对比。若仍未建图，请在「索引与图谱管理」中点击「仅构建本地索引」。"
	} else if graphErr != nil {
		trace.Status = "failed"
		slog.Warn("KG-RAG 图谱不可用", "errorType", fmt.Sprintf("%T", graphErr))
		graph["message"] = "图谱不可用，请检查 Neo4j 和图类型后重新构建索引。"
	}
	if version > 0 && graphErr != nil {
		graph["message"] = fmt.Sprintf("正式版 V%d 图谱不可用，请检查 Neo4j 和发布管理中的同步状态。", version)
	}
	response["graph"], _ = json.Marshal(graph)
	trace.begin("")
	graphTime := trace.since.Sub(graphStart)
	var lightTime time.Duration
	if path == "/search" {
		trace.Version = fmt.Sprint(version)
		response["graphTrace"], _ = json.Marshal(trace)
		sqlStart := time.Now()
		ids := make([]string, 0, len(expected))
		for id := range expected {
			ids = append(ids, id)
		}
		var current map[string]string
		verified, rawVersions, err := readVersionDataset(ctx, s.db, ids, req.GraphVersion)
		if err != nil {
			fail(c, err)
			return
		}
		if err := json.Unmarshal(rawVersions, &current); err != nil {
			fail(c, err)
			return
		}
		if !maps.Equal(current, expected) {
			c.JSON(409, gin.H{"error": "命中商品的审核状态或证据已变化，请重新构建索引"})
			return
		}
		var rows []struct {
			ID          string
			SKU         string
			Model       string
			Association json.RawMessage
		}
		if err = json.Unmarshal(verified, &rows); err != nil {
			fail(c, err)
			return
		}
		sources := map[string]any{}
		for _, row := range rows {
			sources[row.ID] = gin.H{"sku": row.SKU, "model": row.Model, "association": row.Association}
		}
		response["sources"], _ = json.Marshal(sources)
		sqlTime = time.Since(sqlStart)
		lightStart := time.Now()
		light := s.compareLight(ctx, snapshot, req.Query, req.TopK, req.GraphVersion)
		lightTime = time.Since(lightStart)
		response["light"], _ = json.Marshal(light)
	}
	if path == "/index" && req.Light {
		if !lightSnapshot.MatchString(snapshot) {
			c.JSON(502, gin.H{"error": "快照标识无效，未启动 LightRAG"})
			return
		}
		startLight(snapshot, products, versions, false, "")
		response["light"], _ = json.Marshal(lightState())
	}
	response["timing"], _ = json.Marshal(gin.H{
		"lightMs":   lightTime.Seconds() * 1000,
		"graphMs":   graphTime.Seconds() * 1000,
		"sqlMs":     sqlTime.Seconds() * 1000,
		"serviceMs": searchTime.Seconds() * 1000,
		"serverMs":  time.Since(started).Seconds() * 1000,
	})
	c.JSON(200, response)
}

func hitVersions(response map[string]json.RawMessage, k int) (map[string]string, error) {
	versions := make(map[string]string)
	for _, key := range []string{"vector", "hybrid"} {
		var hits []struct {
			Doc     struct{ ID string }
			Version string
		}
		if json.Unmarshal(response[key], &hits) != nil || len(hits) == 0 || len(hits) > k {
			return nil, errors.New("invalid ranking")
		}
		for _, hit := range hits {
			id := hit.Doc.ID
			if id == "" || hit.Version == "" || (versions[id] != "" && versions[id] != hit.Version) {
				return nil, errors.New("invalid evidence version")
			}
			versions[id] = hit.Version
		}
	}
	return versions, nil
}

func requestedRelease(c *gin.Context) (int64, bool) {
	release, err := strconv.ParseInt(c.DefaultQuery("release", "0"), 10, 64)
	if err != nil || release < 0 {
		bad(c, "无效的发布版本")
		return 0, false
	}
	return release, true
}

func (s server) indexStatus(c *gin.Context) {
	release, ok := requestedRelease(c)
	if !ok {
		return
	}
	ctx, cancel := context.WithTimeout(c.Request.Context(), 3*time.Second)
	defer cancel()
	var queue json.RawMessage
	if s.autoRAG && release == 0 {
		err := s.db.QueryRow(ctx, `select json_build_object(
 'pending',count(*) filter(where processed_at is null),
 'retrying',count(*) filter(where processed_at is null and attempts>0),
 'last', (select json_build_object('at',processed_at,'ms',duration_ms)
 from catalog.rag_outbox where processed_at is not null order by processed_at desc limit 1))
 from catalog.rag_outbox`).Scan(&queue)
		if err != nil {
			fail(c, err)
			return
		}
	}
	req, _ := http.NewRequestWithContext(ctx, http.MethodGet, fmt.Sprintf("%s/index?release=%d", ragURL, release), nil)
	resp, err := ragHTTP.Do(req)
	var result struct {
		Release    int64           `json:"release,omitempty"`
		Index      json.RawMessage `json:"index"`
		Busy       bool            `json:"busy"`
		Queue      json.RawMessage `json:"queue"`
		LightReady bool            `json:"lightReady"`
	}
	if err == nil {
		defer resp.Body.Close()
	}
	if err != nil || resp.StatusCode != 200 || json.NewDecoder(io.LimitReader(resp.Body, 65536)).Decode(&result) != nil || result.Index == nil || result.Release != release {
		c.JSON(503, gin.H{"error": "无法读取索引状态，请检查检索服务"})
		return
	}
	if release > 0 {
		var index struct{ Snapshot string }
		if json.Unmarshal(result.Index, &index) == nil && lightSnapshot.MatchString(index.Snapshot) {
			dir := ".rag/light/" + index.Snapshot + "/"
			if raw, err := os.ReadFile(dir + "versions.json"); err == nil {
				_, hashes, err := readVersionDataset(ctx, s.db, nil, release)
				var stored, current map[string]string
				result.LightReady = err == nil && json.Unmarshal(raw, &stored) == nil && json.Unmarshal(hashes, &current) == nil && len(stored) > 0 && maps.Equal(stored, current)
				for _, file := range []string{"graph_chunk_entity_relation.graphml", "kv_store_full_docs.json", "kv_store_doc_status.json", "kv_store_text_chunks.json", "vdb_chunks.json", "vdb_entities.json", "vdb_relationships.json"} {
					if info, err := os.Stat(dir + file); err != nil || !info.Mode().IsRegular() || info.Size() == 0 {
						result.LightReady = false
						break
					}
				}
			}
		}
	}
	result.Queue = queue
	c.JSON(200, result)
}

// Each boundary closes the preceding interval. Neo4j retries append to the
// sequence, so the children cover the graph stage exactly once.
type graphTrace struct {
	Route    string      `json:"route"`
	Status   string      `json:"status"`
	Version  string      `json:"version"`
	Codes    int         `json:"codes"`
	Hybrid   int         `json:"hybrid"`
	Products int         `json:"products"`
	Edges    int         `json:"edges"`
	Added    int         `json:"added"`
	Steps    []graphStep `json:"steps"`
	phase    string
	since    time.Time
}

type graphStep struct {
	Name string  `json:"name"`
	MS   float64 `json:"ms"`
}

func (t *graphTrace) begin(name string) {
	now := time.Now()
	t.Steps = append(t.Steps, graphStep{t.phase, now.Sub(t.since).Seconds() * 1000})
	t.since, t.phase = now, name
}

var miotModel = regexp.MustCompile(`(?i)\b[a-z][a-z0-9_-]*[.][a-z0-9_-]+[.][a-z0-9_-]+(?:[.][a-z0-9_-]+)*\b`)

func graphRoute(query string, codes []string) (string, string) {
	models := miotModel.FindAllString(strings.ToLower(query), -1)
	if len(models) == 0 {
		if len(codes) > 0 {
			return "capability", ""
		}
		return "skip", ""
	}
	for _, m := range models[1:] {
		if m != models[0] {
			return "multiple", ""
		}
	}
	for _, word := range []string{"相似", "类似", "相同能力", "相同的能力", "共同能力", "共享", "同样", "其他型号", "其它型号", "其他设备", "其它设备", "关联扩展", "哪些型号", "哪些设备", "一样"} {
		if strings.Contains(query, word) {
			return "related", models[0]
		}
	}
	if len(codes) > 0 {
		return "combined", models[0]
	}
	return "model", models[0]
}

func addGraphVersion(expected map[string]string, row map[string]any) bool {
	id, _ := row["id"].(string)
	digest, _ := row["digest"].(string)
	if id == "" || digest == "" || (expected[id] != "" && expected[id] != digest) {
		return false
	}
	expected[id] = digest
	delete(row, "digest")
	return true
}
