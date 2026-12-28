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
	for _, body := range []string{`{`, `{"query":"  ","topK":1}`, `{"query":"开关","topK":0}`, `{"query":"开关","topK":11}`, `{"query":"` + strings.Repeat("人", 201) + `","topK":1}`} {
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
	const batch = "rag-test-transaction-only"
	_, err = tx.Exec(ctx, `insert into catalog.collection_items(batch_id,item_key,item_kind,payload,source_url,captured_at,review_status,content_hash)
 values($1,'sample','shop_product','{"Confirmed":true,"Name":"开关"}','','now','approved','fixture')`, batch)
	if err != nil {
		t.Fatal(err)
	}
	calls := 0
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
		return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(`{"startup":{},"stages":[]}`))}, nil
	})}
	run := func() {
		t.Helper()
		if err := processRAG(ctx, tx, client); err != nil {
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
	if calls != 2 {
		t.Fatal("expected exactly one revocation", calls)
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
