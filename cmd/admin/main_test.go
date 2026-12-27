package main

import (
	"net/http/httptest"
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
	for _, q := range []string{"page=-1", "page=abc", "kind=other", "page=999999", "queue=bad", "queue=ready&kind=capability"} {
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
