package main

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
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
