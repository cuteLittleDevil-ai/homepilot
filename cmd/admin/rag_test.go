package main

import (
	"net/http/httptest"
	"strings"
	"testing"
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
