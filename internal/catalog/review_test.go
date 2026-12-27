package catalog

import (
	"errors"
	"testing"
)

func TestReviewValidation(t *testing.T) {
	b := Binding{Brand: "A", Name: "B", SKU: "C", URL: "https://example.org/item", Confirmed: true}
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

func TestProductReviewFields(t *testing.T) {
	zero, negative, large := int64(0), int64(-1), int64(9007199254740992)
	b := Binding{Brand: "品牌", Name: "灯", SKU: "S1", URL: "https://example.org/spec", Confirmed: true,
		PriceFen: &zero, PriceURL: "https://example.org/offer", Protocols: []string{"蓝牙 Mesh", "Wi-Fi"}, ProtocolURL: "https://example.org/spec"}
	if !b.valid() {
		t.Fatal("zero and multiple protocols should be supported")
	}
	for _, mutate := range []func(*Binding){
		func(b *Binding) { b.PriceFen = &negative }, func(b *Binding) { b.PriceFen = &large },
		func(b *Binding) { b.PriceURL = "" }, func(b *Binding) { b.PriceFen = nil },
		func(b *Binding) { b.ProtocolURL = "http://example.org" },
		func(b *Binding) { b.Protocols = nil }, func(b *Binding) { b.ProtocolURL = "" },
		func(b *Binding) { b.Protocols = []string{"Wi-Fi", "wi-fi"} }, func(b *Binding) { b.Protocols = []string{" "} },
	} {
		invalid := b
		mutate(&invalid)
		if invalid.valid() {
			t.Fatalf("accepted invalid product fields: %+v", invalid)
		}
	}
}
