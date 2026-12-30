package main

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/cuteLittleDevil-ai/homepilot/internal/catalog"
)

func TestRAGInvalidInput(t *testing.T) {
	h := server{}.routes("127.0.0.1:8090")
	for _, body := range []string{`{"query":"开关","topK":1,"graphVersion":-1}`, `{`, `{"query":"  ","topK":1}`, `{"query":"开关","topK":0}`, `{"query":"开关","topK":11}`, `{"query":"` + strings.Repeat("人", 201) + `","topK":1}`} {
		r := httptest.NewRequest("POST", "http://127.0.0.1:8090/api/rag/compare", strings.NewReader(body))
		r.Header.Set("Content-Type", "application/json")
		r.Header.Set("X-HomePilot", "admin")
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		if w.Code != 400 {
			t.Fatalf("expected 400, got %d", w.Code)
		}
	}
}

type ragTransport func(*http.Request) (*http.Response, error)

func (f ragTransport) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func TestRAGService(t *testing.T) {
	for _, tc := range []struct {
		name   string
		status int
		body   string
		want   int
	}{
		{"ready", 200, `{"stages":[],"startup":{"rssMB":480}}`, 200},
		{"invalid", 200, `{}`, 502},
		{"missing", 409, "", 409},
		{"busy", 429, "", 429},
		{"down", 503, "", 502},
		{"timeout", 0, "", 504},
	} {
		t.Run(tc.name, func(t *testing.T) {
			client := &http.Client{Transport: ragTransport(func(r *http.Request) (*http.Response, error) {
				if r.URL.String() != ragURL+"/search" || r.Method != "POST" || r.Header.Get("X-HomePilot") != "admin" {
					t.Fatal("invalid retrieval request")
				}
				if tc.status == 0 {
					return nil, context.DeadlineExceeded
				}
				return &http.Response{StatusCode: tc.status, Body: io.NopCloser(strings.NewReader(tc.body))}, nil
			})}
			_, status := callRAG(t.Context(), client, "/search", []byte("{}"))
			if status != tc.want {
				t.Fatalf("got %d, want %d", status, tc.want)
			}
		})
	}
}

func TestRAGVersions(t *testing.T) {
	row := json.RawMessage(`[{"doc":{"id":"a"},"version":"1"}]`)
	response := map[string]json.RawMessage{"vector": row, "hybrid": row}
	if got, err := hitVersions(response, 1); err != nil || len(got) != 1 || got["a"] != "1" {
		t.Fatal(got, err)
	}
	for _, invalid := range []string{`[]`, `[{}]`, `[{"doc":{"id":"a"},"version":"2"}]`, `[{},{}]`} {
		response["hybrid"] = json.RawMessage(invalid)
		if _, err := hitVersions(response, 1); err == nil {
			t.Fatal(invalid)
		}
	}
}

// Exercise the actual migration inside an uncommitted fixture transaction.
func TestRAGOutbox(t *testing.T) {
	if os.Getenv("HOMEPILOT_TEST_OUTBOX") != "1" {
		t.Skip("requires migrated local development database")
	}
	t.Chdir("../..")
	ctx := t.Context()
	db, err := catalog.Open(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	tx, err := db.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback(context.Background())
	locked, err := lockIndex(ctx, tx)
	if err != nil || !locked {
		t.Fatal("index busy", err)
	}
	var pending int
	if err = tx.QueryRow(ctx, "select count(*) from catalog.rag_outbox where processed_at is null").Scan(&pending); err != nil || pending != 0 {
		t.Fatal("need idle outbox", err)
	}
	const baseline = "rag-test-baseline"
	if _, err := tx.Exec(ctx, `insert into catalog.collection_items(batch_id,item_key,item_kind,payload,source_url,captured_at,review_status,content_hash)
 values($1,'sample','shop_product','{"Confirmed":true,"Name":"传感器"}','','now','approved','baseline')`, baseline); err != nil {
		t.Fatal(err)
	}
	if tag, err := tx.Exec(ctx, finishRAG, []string{baseline}, []int64{1}, 200, 10); err != nil || tag.RowsAffected() != 1 {
		t.Fatal("baseline acknowledgement", err)
	}
	const batch = "rag-test-transaction-only"
	_, err = tx.Exec(ctx, `insert into catalog.collection_items(batch_id,item_key,item_kind,payload,source_url,captured_at,review_status,content_hash)
 values($1,'sample','shop_product','{"Confirmed":true,"Name":"开关"}','','now','approved','fixture')`, batch)
	if err != nil {
		t.Fatal(err)
	}
	calls := 0
	builds := 0
	snapshot := strings.Repeat("a", 64)
	var all, hashes json.RawMessage
	build := func(_ context.Context, version int64, key string, products, versions json.RawMessage) error {
		builds++
		if version >= 0 || key != snapshot || string(products) != string(all) || string(versions) != string(hashes) {
			t.Fatal("wrong graph snapshot")
		}
		if builds == 1 {
			return io.ErrUnexpectedEOF
		}
		return nil
	}
	client := &http.Client{Transport: ragTransport(func(r *http.Request) (*http.Response, error) {
		calls++
		var req struct {
			Batches  []string
			Products []struct{ ID string }
			Versions map[string]string
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil || r.URL.Path != "/sync" || len(req.Batches) != 1 || req.Batches[0] != batch {
			t.Fatal(err, req)
		}
		if calls == 1 {
			if len(req.Products) != 1 || req.Products[0].ID != batch || req.Versions[batch] == "" {
				t.Fatal(req)
			}
			return &http.Response{StatusCode: 429, Body: http.NoBody}, nil
		}
		if len(req.Products) != 0 || len(req.Versions) != 0 {
			t.Fatal(req)
		}
		all, hashes, err = readDataset(ctx, tx, nil)
		if err != nil || string(hashes) == "{}" {
			t.Fatal("need baseline products", err)
		}
		body := `{"startup":{},"stages":[],"snapshot":"` + snapshot + `","versions":` + string(hashes) + `}`
		return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(body))}, nil
	})}
	run := func() {
		t.Helper()
		if err := processRAG(ctx, tx, client, build); err != nil {
			t.Fatal(err)
		}
	}
	run()
	run()
	if calls != 1 {
		t.Fatal("retry did not back off", calls)
	}
	if _, err = tx.Exec(ctx, "update catalog.collection_items set review_status='revoked' where batch_id=$1", batch); err != nil {
		t.Fatal(err)
	}
	if tag, err := tx.Exec(ctx, finishRAG, []string{batch}, []int64{1}, 200, 10); err != nil || tag.RowsAffected() != 0 {
		t.Fatal("stale acknowledgement", err)
	}
	run()
	run()
	if calls != 2 || builds != 1 {
		t.Fatal("graph retry did not back off", calls, builds)
	}
	if tag, err := tx.Exec(ctx, "update catalog.rag_outbox set retry_at=now() where batch_id=$1 and processed_at is null and last_status=503", batch); err != nil || tag.RowsAffected() != 1 {
		t.Fatal("failed graph was acknowledged", err)
	}
	run()
	run()
	if calls != 3 || builds != 2 {
		t.Fatal("graph retry not acknowledged", calls, builds)
	}
}

func TestRAGGraphTrace(t *testing.T) {
	start := time.Now()
	trace := graphTrace{since: start, phase: "prepare"}
	for _, phase := range []string{"driver", "transaction", "snapshot", "finish", "snapshot", "finish", "merge", ""} {
		trace.begin(phase)
	}
	var total float64
	for i, name := range []string{"prepare", "driver", "transaction", "snapshot", "finish", "snapshot", "finish", "merge"} {
		step := trace.Steps[i]
		if step.Name != name || step.MS < 0 {
			t.Fatal(step)
		}
		total += step.MS
	}
	if diff := total - trace.since.Sub(start).Seconds()*1000; diff > 1e-6 || diff < -1e-6 {
		t.Fatal(diff)
	}
}

func TestRAGGraphRoutes(t *testing.T) {
	const model = "xiaomi.switch.pro3"
	for _, tc := range []struct {
		query        string
		codes        []string
		route, model string
	}{
		{"XIAOMI.SWITCH.PRO3", nil, "model", model},
		{"双击", []string{"double-click"}, "capability", ""},
		{"请问xiaomi.switch.pro3支持双击吗", []string{"double-click"}, "combined", model},
		{"与 xiaomi.switch.pro3 一样支持双击的其他设备", []string{"double-click"}, "related", model},
		{"xiaomi.sensor_occupy.03 相似产品", nil, "related", "xiaomi.sensor_occupy.03"},
		{"xiaomi.switch.pro3 和 xiaomi.switch.pro2", nil, "multiple", ""},
		{"zzzz", nil, "skip", ""},
	} {
		route, id := graphRoute(tc.query, tc.codes)
		if route != tc.route || id != tc.model {
			t.Errorf("%s: %s %s", tc.query, route, id)
		}
	}
}

func TestRAGGraphSourceVersion(t *testing.T) {
	expected := map[string]string{"target": "v"}
	source := map[string]any{"id": "source", "digest": "first"}
	if !addGraphVersion(expected, source) || source["digest"] != nil || expected["source"] != "first" {
		t.Fatal(source, expected)
	}
	if addGraphVersion(expected, map[string]any{"id": "source", "digest": "changed"}) || addGraphVersion(expected, nil) {
		t.Fatal("accepted conflicting or missing evidence")
	}
}

func TestSyncPreviewGuard(t *testing.T) {
	snapshot := `"` + strings.Repeat("b", 64) + `"`
	for _, tc := range []struct {
		key, indexed, current string
		want                  int
	}{
		{snapshot, "{}", "{}", 200},
		{snapshot, `{"a":"old"}`, `{"a":"new"}`, 409},
		{snapshot, "null", "{}", 502},
		{`"invalid"`, "{}", "{}", 502},
	} {
		result := map[string]json.RawMessage{"snapshot": json.RawMessage(tc.key), "versions": json.RawMessage(tc.indexed)}
		if got := syncPreview(t.Context(), result, nil, json.RawMessage(tc.current), nil); got != tc.want {
			t.Fatalf("got %d, want %d", got, tc.want)
		}
	}
}

func TestRAGLinkedCapabilities(t *testing.T) {
	if os.Getenv("HOMEPILOT_TEST_OUTBOX") != "1" {
		t.Skip("requires migrated local development database")
	}
	t.Chdir("../..")
	ctx := t.Context()
	db, err := catalog.Open(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	tx, err := db.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback(context.Background())
	const shop = "kg-link-test"
	exec := func(sql string, args ...any) {
		t.Helper()
		if _, err := tx.Exec(ctx, sql, args...); err != nil {
			t.Fatal(err)
		}
	}
	exec(`insert into catalog.collection_items(batch_id,item_key,item_kind,payload,source_url,captured_at,review_status,content_hash)
 values ('kg-link-test','p','shop_product','{"Name":"test"}','',now(),'pending','test'),
 ('kg-link-test','a','auto_model','{"model":"test.kg.a"}','',now(),'pending','test')`)
	check := func(mode, want string) {
		t.Helper()
		data, _, err := readDataset(ctx, tx, []string{shop})
		var rows []struct {
			Association struct{ Mode string }
			Members     []struct{ Code string }
		}
		if err != nil || json.Unmarshal(data, &rows) != nil || len(rows) != 1 || rows[0].Association.Mode != mode {
			t.Fatal(err, string(data))
		}
		if want == "" && len(rows[0].Members) != 0 || want != "" && (len(rows[0].Members) != 1 || rows[0].Members[0].Code != want) {
			t.Fatal(string(data))
		}
	}
	check("auto", "")
	for i, model := range []string{"test.kg.a", "test.kg.a", "test.kg.b"} {
		batch := shop + model + string(rune('1'+i))
		exec(`insert into catalog.collection_items(batch_id,item_key,item_kind,payload,source_url,captured_at,review_status,content_hash)
 values ($1,'d','device',jsonb_build_object('model',$2::text,'version',$3::int),'',now(),'pending','test'),
 ($1,'s/1/event/1','capability',jsonb_build_object('kind','DECLARES','memberKind','event','type','urn:miot-spec-v2:event:'||$1||':1','service','urn:miot-spec-v2:service:light:1'),'',now(),'pending','test'),
 ($1,'s/1/event/2','capability','{"kind":"DECLARES","type":"urn:miot-spec-v2:event:bad:1"}','',now(),'rejected','test')`, batch, model, i+1)
	}
	check("auto", shop+"test.kg.a2")
	exec(`update catalog.collection_items set payload='{"model":"test.kg.b","manual":true}' where batch_id=$1 and item_kind='auto_model'`, shop)
	check("manual", shop+"test.kg.b3")
	exec(`update catalog.collection_items set review_status='revoked' where batch_id=$1 and item_kind='capability' and review_status='pending'`, shop+"test.kg.b3")
	check("manual", "")
	exec(`update catalog.collection_items set review_status='revoked' where batch_id=$1 and item_kind='auto_model'`, shop)
	check("none", "")
}

func TestRAGInvalidRelease(t *testing.T) {
	h := server{}.routes("127.0.0.1:8090")
	for _, path := range []string{"index?release=-1", "light/incremental?release=oops", "index?release=9223372036854775808"} {
		r := httptest.NewRequest("GET", "http://127.0.0.1:8090/api/rag/"+path, nil)
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		if w.Code != 400 {
			t.Fatalf("%s: %d", path, w.Code)
		}
	}
}

func TestRAGReleasedDataset(t *testing.T) {
	if os.Getenv("HOMEPILOT_TEST_RELEASE_RAG") != "1" {
		t.Skip("requires local releases with synchronized graphs")
	}
	t.Chdir("../..")
	ctx := t.Context()
	db, err := catalog.Open(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	rows, err := db.Query(ctx, `select release_id,count(*) from catalog.devices join catalog.catalog_versions using(release_id) where graph_status='ready' group by release_id`)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	count := 0
	for rows.Next() {
		var id int64
		var n int
		if err := rows.Scan(&id, &n); err != nil {
			t.Fatal(err)
		}
		raw, versions, err := readVersionDataset(ctx, db, nil, id)
		if err != nil {
			t.Fatal(err)
		}
		var products []ragProduct
		var hashes map[string]string
		if json.Unmarshal(raw, &products) != nil || json.Unmarshal(versions, &hashes) != nil || len(products) != n || len(hashes) != n {
			t.Fatalf("V%d expected %d products", id, n)
		}
		total := 0
		for _, p := range products {
			var members []struct{ Service, Kind, Code, URL string }
			graph, err := catalog.ReadGraph(ctx, id, p.ID)
			if err != nil {
				t.Fatal(err)
			}
			evidence, ok := graph["members"].([]any)
			if !p.Published || !ok || hashes[p.ID] == "" || json.Unmarshal(p.Members, &members) != nil || len(members) != len(evidence) {
				t.Fatalf("V%d invalid evidence %s", id, p.ID)
			}
			seen := map[[2]string]int{}
			for _, m := range members {
				seen[[2]string{m.Service + "." + m.Kind + "." + m.Code, m.URL}]++
			}
			for _, item := range evidence {
				edge := item.(map[string]any)
				key := [2]string{edge["code"].(string), edge["url"].(string)}
				if seen[key] == 0 {
					t.Fatalf("V%d %s missing %s", id, p.ID, key[0])
				}
				seen[key]--
			}
			total += len(members)
		}
		t.Logf("V%d products=%d declarations=%d", id, n, total)
		count++
	}
	if rows.Err() != nil || count == 0 {
		t.Fatalf("missing releases: %v", rows.Err())
	}
}
