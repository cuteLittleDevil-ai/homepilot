package catalog

import (
	"errors"
	"testing"
)

func TestReviewValidation(t *testing.T) {
	b := Binding{"A", "B", "C", "https://example.org/item", true}
	if !b.valid() {
		t.Fatal("valid binding rejected")
	}
	for _, s := range []string{"", "javascript:test", "https://u:p@site", "http://localhost"} {
		b.URL = s
		if b.valid() {
			t.Fatal(s)
		}
	}
	for _, d := range []Decision{{}, {Status: "approved", Items: []Ref{{}}}, {Status: "pending", Note: "abc", Items: []Ref{{}}}} {
		if !errors.Is(Review(t.Context(), nil, d), ErrDecision) {
			t.Fatal(d)
		}
	}
}
