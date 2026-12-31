package main

import (
	"encoding/json"
	"github.com/cuteLittleDevil-ai/homepilot/internal/catalog"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
)

func TestLocalOnly(t *testing.T) {
	h := server{}.routes("127.0.0.1:8090")
	for _, target := range []string{"http://other.test/api/overview", "http://127.0.0.1:8090/api/overview"} {
		r := httptest.NewRequest("POST", target, nil)
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		if w.Code != 403 {
			t.Fatal(w.Code)
		}
	}
}

func TestInvalidFilters(t *testing.T) {
	h := server{}.routes("127.0.0.1:8090")
	for _, q := range []string{"page=-1", "page=abc", "kind=other", "page=999999", "queue=bad", "queue=ready&kind=capability", "queue=products&kind=capability", "queue=review&kind=capability", "community=bad", "community=1&queue=products"} {
		w := httptest.NewRecorder()
		h.ServeHTTP(w, httptest.NewRequest("GET", "http://127.0.0.1:8090/api/items?"+q, nil))
		if w.Code != 400 {
			t.Fatal(q, w.Code)
		}
	}
}

func TestGraphRequiresVersion(t *testing.T) {
	h := server{}.routes("127.0.0.1:8090")
	for _, value := range []string{"", "-1", "bad"} {
		w := httptest.NewRecorder()
		h.ServeHTTP(w, httptest.NewRequest("GET", "http://127.0.0.1:8090/api/graph?version="+value, nil))
		if w.Code != 400 {
			t.Fatal(value, w.Code)
		}
	}
}

func TestCommunityMatchEndpoint(t *testing.T) {
	t.Chdir("../..")
	h := server{}.routes("127.0.0.1:8090")
	w := httptest.NewRecorder()
	h.ServeHTTP(w, httptest.NewRequest("GET", "http://127.0.0.1:8090/api/community/match", nil))
	if w.Code != 400 {
		t.Fatalf("expected 400 for missing query, got %d", w.Code)
	}
	w = httptest.NewRecorder()
	h.ServeHTTP(w, httptest.NewRequest("GET", "http://127.0.0.1:8090/api/community/match?model=xiaomi.switch.pro1", nil))
	if w.Code != 200 {
		t.Fatalf("expected 200, got %d", w.Code)
	}
	var resp struct {
		Loaded  int
		Matches []struct {
			SKUs []string
		}
	}
	if err := json.Unmarshal(w.Body.Bytes(), &resp); err != nil {
		t.Fatal(err)
	}
	if resp.Loaded > 0 && (len(resp.Matches) == 0 || len(resp.Matches[0].SKUs) == 0) {
		t.Fatalf("expected XiaomiGateway3 match for xiaomi.switch.pro1, got %+v", resp)
	}
}

func TestScheduleConfigEndpoint(t *testing.T) {
	sc := newScheduler(t.TempDir(), nil)
	h := server{sched: sc}.routes("127.0.0.1:8090")

	post := func(body string) *httptest.ResponseRecorder {
		r := httptest.NewRequest("POST", "http://127.0.0.1:8090/api/schedule", strings.NewReader(body))
		r.Header.Set("Content-Type", "application/json")
		r.Header.Set("X-HomePilot", "admin")
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		return w
	}
	if w := post(`{"enabled":true,"timeOfDay":"25:00","limit":3}`); w.Code != 400 {
		t.Fatalf("expected 400 for invalid time, got %d", w.Code)
	}
	if w := post(`{"enabled":true,"timeOfDay":"03:30","limit":5,"ocr":false}`); w.Code != 200 {
		t.Fatalf("expected 200 for valid schedule, got %d: %s", w.Code, w.Body.String())
	}
	w := httptest.NewRecorder()
	h.ServeHTTP(w, httptest.NewRequest("GET", "http://127.0.0.1:8090/api/schedule", nil))
	if w.Code != 200 || !strings.Contains(w.Body.String(), `"timeOfDay":"03:30"`) || !strings.Contains(w.Body.String(), `"enabled":true`) {
		t.Fatalf("unexpected GET /api/schedule: %d %s", w.Code, w.Body.String())
	}
}

// Read-only check against an isolated catalog with both linked and unlinked specifications.
func TestIsolatedCatalogSections(t *testing.T) {
	if os.Getenv("HOMEPILOT_ISOLATED") != "1" {
		t.Skip("requires isolated PostgreSQL")
	}
	t.Chdir("../..")
	db, err := catalog.Open(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	h := server{db: db}.routes("127.0.0.1:8090")
	get := func(path string, dst any) {
		t.Helper()
		w := httptest.NewRecorder()
		h.ServeHTTP(w, httptest.NewRequest("GET", "http://127.0.0.1:8090/api/"+path, nil))
		if w.Code != 200 {
			t.Fatalf("%s: %d", path, w.Code)
		}
		if err := json.Unmarshal(w.Body.Bytes(), dst); err != nil {
			t.Fatal(err)
		}
	}
	var o struct{ Products, Technical, Pending, Total int }
	get("overview", &o)
	if o.Products == 0 || o.Technical == 0 {
		t.Skip("requires both product and technical records")
	}
	count := func(queue string) int {
		var list struct {
			Total int
			Items []struct {
				Binding      json.RawMessage
				Capabilities int
			}
		}
		get("items?queue="+queue, &list)
		for _, row := range list.Items {
			linked := string(row.Binding) != "null"
			if (queue == "products" && !linked) || (queue == "ready" && (linked || row.Capabilities == 0)) || (queue == "missing" && (linked || row.Capabilities != 0)) {
				t.Fatalf("wrong record in %s", queue)
			}
		}
		return list.Total
	}
	if count("ready")+count("missing") != o.Technical || count("products") != o.Products || count("review") != o.Total || count("review&status=pending") != o.Pending {
		t.Fatal("catalog sections disagree with overview")
	}
}

func TestAdminEndpoints(t *testing.T) {
	for _, tc := range []struct{ mode, listen, rag string }{
		{"", "127.0.0.1:8090", "http://127.0.0.1:8000"},
		{"true", "127.0.0.1:8090", "http://127.0.0.1:8000"},
		{"1", "0.0.0.0:8090", "http://rag:8000"},
	} {
		t.Setenv("HOMEPILOT_COMPOSE", tc.mode)
		listen, host, rag := adminEndpoints(8090)
		if listen != tc.listen || host != "127.0.0.1:8090" || rag != tc.rag {
			t.Fatal(tc.mode, listen, host, rag)
		}
		req := httptest.NewRequest("GET", "http://"+host+"/", nil)
		req.Header.Set("Origin", "http://other.test")
		w := httptest.NewRecorder()
		server{}.routes(host).ServeHTTP(w, req)
		if w.Code != 403 {
			t.Fatal(w.Code)
		}
	}
}
