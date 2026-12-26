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
