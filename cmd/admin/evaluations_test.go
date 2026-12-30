package main

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http/httptest"
	"os"
	"strings"
	"testing"

	"github.com/cuteLittleDevil-ai/homepilot/internal/catalog"
	"github.com/gin-gonic/gin"
)

func TestEvalInvalidStartAndBusy(t *testing.T) {
	h := server{}.routes("127.0.0.1:8090")
	for _, body := range []string{`{}`, `{"version":2,"split":"other"}`, `{"version":-1,"split":"test"}`} {
		req := httptest.NewRequest("POST", "http://127.0.0.1:8090/api/evaluations", strings.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("X-HomePilot", "admin")
		w := httptest.NewRecorder()
		h.ServeHTTP(w, req)
		if w.Code != 400 {
			t.Fatal(w.Code)
		}
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	m := evaluationRunner{dir: t.TempDir(), active: "abc", cancel: cancel}
	w := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(w)
	c.Request = httptest.NewRequest("POST", "/", strings.NewReader(`{"version":2,"split":"test"}`))
	m.start(server{}, c)
	if w.Code != 409 {
		t.Fatal(w.Code)
	}
	c.Params = gin.Params{{Key: "id", Value: "abc"}}
	m.stop(c)
	if ctx.Err() == nil {
		t.Fatal("cancel not signaled")
	}
}

func TestEvalReviewIsolation(t *testing.T) {
	m := evaluationRunner{dir: t.TempDir()}
	r := evalReport{Version: 2, Split: "dev"}
	products := []evalProduct{{ID: "p", Name: "开关", SKU: "XMQBKG05LM"}}
	if _, err := m.prepare(&r, products); err != nil {
		t.Fatal(err)
	}
	if len(r.Cases[0].Gold) != 1 || r.Cases[0].ReviewedAt != "" {
		t.Fatal(r.Cases[0])
	}
	v := evalReview{Query: "人工修订", Gold: []string{"wrong"}, ReviewedAt: "t"}
	if r.applyReview(0, v) == nil {
		t.Fatal("foreign annotation")
	}
	v.Gold = []string{}
	if err := saveJSON(m.reviewPath(2, "dev"), map[int]evalReview{0: v}); err != nil {
		t.Fatal(err)
	}
	for _, ver := range []int64{1, 2} {
		next := evalReport{Version: ver, Split: "dev"}
		if _, err := m.prepare(&next, products); err != nil {
			t.Fatal(err)
		}
		if (next.Cases[0].Query == v.Query) != (ver == 2) || len(r.Cases[0].Gold) != 1 {
			t.Fatal("review affected another version or past report")
		}
	}
}

func TestEvalReviewAPI(t *testing.T) {
	if os.Getenv("HOMEPILOT_TEST_RELEASE_RAG") != "1" {
		t.Skip("requires local synchronized releases")
	}
	t.Chdir("../..")
	db, err := catalog.Open(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	m := evaluationRunner{dir: t.TempDir()}
	send := func(body string, want int) {
		w := httptest.NewRecorder()
		c, _ := gin.CreateTestContext(w)
		c.Request = httptest.NewRequest("POST", "/api/evaluations/cases?version=2&split=dev", bytes.NewBufferString(body))
		m.questions(server{db: db}, c)
		if w.Code != want {
			t.Fatal(w.Code, w.Body.String())
		}
		if want == 200 {
			var out struct{ Cases []evalCase }
			if json.Unmarshal(w.Body.Bytes(), &out) != nil || out.Cases[0].ReviewedAt == "" || out.Cases[0].Query != "样例" {
				t.Fatal("review not applied")
			}
		}
	}
	empty := `{"revision":"catalog-1","index":0,"query":"样例","gold":[],"empty":true}`
	send(strings.ReplaceAll(empty, "true", "false"), 400)
	send(empty, 200)
	send(empty, 409)
}
