package main

import (
	"net/http/httptest"
	"os/exec"
	"reflect"
	"strings"
	"testing"
	"time"
)

func TestRAGLightBuildGuard(t *testing.T) {
	h := server{}.routes("127.0.0.1:8090")
	lightJob.Lock()
	previous := lightJob.status
	lightJob.status = lightStatus{Running: true}
	lightJob.Unlock()
	defer func() { lightJob.Lock(); lightJob.status = previous; lightJob.Unlock() }()
	for body, want := range map[string]int{`{}`: 400, `{"signature":"bad"}`: 400, `{"signature":"` + strings.Repeat("a", 64) + `"}`: 409} {
		r := httptest.NewRequest("POST", "http://127.0.0.1:8090/api/rag/light/incremental", strings.NewReader(body))
		r.Header.Set("Content-Type", "application/json")
		r.Header.Set("X-HomePilot", "admin")
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		if w.Code != want {
			t.Fatalf("incremental guard: %d, want %d", w.Code, want)
		}
	}
	for body, want := range map[string]int{`{"light":true}`: 409, `{"light":"true"}`: 400} {
		r := httptest.NewRequest("POST", "http://127.0.0.1:8090/api/rag/index", strings.NewReader(body))
		r.Header.Set("Content-Type", "application/json")
		r.Header.Set("X-HomePilot", "admin")
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		if w.Code != want {
			t.Fatalf("%s: %d", body, w.Code)
		}
	}
	w := httptest.NewRecorder()
	h.ServeHTTP(w, httptest.NewRequest("GET", "http://127.0.0.1:8090/api/rag/light", nil))
	if w.Code != 200 || !strings.Contains(w.Body.String(), `"running":true`) {
		t.Fatal(w.Body.String())
	}
}

func TestRAGLightProgress(t *testing.T) {
	cmd := exec.Command("sh", "-c", `echo sdk-log; echo 'progress {"phase":"extract","done":2,"calls":3}'; exit 1`)
	var events []lightEvent
	err := runLight(cmd, func(event lightEvent) { events = append(events, event) })
	if err == nil || len(events) != 1 || !reflect.DeepEqual(events[0], lightEvent{Phase: "extract", Done: 2, Calls: 3}) {
		t.Fatalf("%v %v", events, err)
	}
}

func TestRAGLightEvidence(t *testing.T) {
	rows := []ragProduct{{ID: "a", Name: "开关", SKU: "XMQBKG05LM", Model: "xiaomi.switch.pro2"}}
	versions := map[string]string{"a": "v1"}
	hits := []lightHit{{ID: "a", SKU: "wrong", Model: "wrong"}}
	if !matchLight(hits, rows, versions, versions) || hits[0].Name != "开关" || hits[0].SKU != rows[0].SKU || hits[0].Model != rows[0].Model {
		t.Fatal("missing verified product")
	}
	if matchLight(hits, rows, versions, map[string]string{"a": "v2"}) || matchLight(hits, nil, versions, versions) || matchLight(append(hits, hits...), rows, versions, versions) {
		t.Fatal("accepted stale, missing or duplicate evidence")
	}
	for _, snapshot := range []string{"../other", strings.Repeat("a", 64)} {
		if (server{}).compareLight(t.Context(), snapshot, "开关", 5, 0)["message"] == nil {
			t.Fatal("missing fallback")
		}
	}
}

func TestRAGLightTrial(t *testing.T) {
	ids := strings.Fields("a b c d e f g h i j")
	if !validTrialIDs(ids) {
		t.Fatal("rejected ten distinct products")
	}
	for _, bad := range [][]string{nil, ids[:9], append(ids, "k"), append(ids[:9:9], "a"), append(ids[:9:9], " ")} {
		if validTrialIDs(bad) {
			t.Fatalf("accepted %v", bad)
		}
	}
	h := server{}.routes("127.0.0.1:8090")
	r := httptest.NewRequest("POST", "http://127.0.0.1:8090/api/rag/light/trial", strings.NewReader(`{"ids":[]}`))
	r.Header.Set("Content-Type", "application/json")
	r.Header.Set("X-HomePilot", "admin")
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	if w.Code != 400 {
		t.Fatal(w.Code)
	}
}

func TestReleaseLightModes(t *testing.T) {
	h := server{}.routes("127.0.0.1:8090")
	for _, query := range []string{"mode=full", "mode=auto&release=0", "mode=invalid&release=2", "mode=auto&release=-1"} {
		r := httptest.NewRequest("GET", "http://127.0.0.1:8090/api/rag/light/incremental?"+query, nil)
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		if w.Code != 400 {
			t.Fatalf("%s got %d", query, w.Code)
		}
	}
}

func TestLightElapsed(t *testing.T) {
	start := time.Now()
	s := lightStatus{Running: true, started: start}
	if s.at(start.Add(-time.Second)).ElapsedMs != 0 || (lightStatus{}).at(start).ElapsedMs != 0 {
		t.Fatal("invalid initial duration")
	}
	s.lightEvent = lightEvent{Phase: "extract", Current: &lightDetail{Ms: 200}}
	if got := s.at(start.Add(65 * time.Second)); got.ElapsedMs != 65000 || got.Current.Ms != 200 {
		t.Fatalf("timers mixed: %+v", got)
	}
	for _, failure := range []string{"", "interrupted"} {
		s.lightEvent = lightEvent{Phase: "save"}
		finished := s.at(start.Add(2*time.Hour + 345*time.Millisecond))
		finished.Running = false
		finished.Error = failure
		if got := finished.at(start.Add(3 * time.Hour)).ElapsedMs; got != 7200345 {
			t.Fatalf("stopped timer = %d", got)
		}
	}
}
