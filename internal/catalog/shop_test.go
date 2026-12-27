package catalog

import (
	"github.com/cuteLittleDevil-ai/homepilot/internal/mishop"
	"testing"
	"time"
)

func TestShopReview(t *testing.T) {
	item := mishop.Item{GoodsID: 9, Digest: "v1", Captured: time.Now(), URL: "https://www.mi.com/shop/buy/detail?product_id=1"}
	r := ShopReview{GoodsID: 9, Digest: "v1", Note: "checked", Binding: Binding{Brand: "小米", Name: "开关", URL: item.URL, Confirmed: true}}
	if r.validate(item) != nil || r.Binding.valid() {
		t.Fatal("only standalone products may omit retail model")
	}
	for _, tc := range []struct {
		change func(*ShopReview)
		want   error
	}{
		{func(v *ShopReview) { v.Digest = "old" }, ErrConflict},
		{func(v *ShopReview) { v.GoodsID++ }, ErrConflict},
		{func(v *ShopReview) { v.Binding.Confirmed = false }, ErrDecision},
		{func(v *ShopReview) { v.Binding.URL = "https://example.com" }, ErrDecision},
		{func(v *ShopReview) { v.Note = " " }, ErrDecision},
		{func(v *ShopReview) { v.Binding.SKU = " " }, ErrDecision},
		{func(v *ShopReview) { v.Binding.Protocols = []string{"Wi-Fi"} }, ErrDecision},
	} {
		v := r
		tc.change(&v)
		if err := v.validate(item); err != tc.want {
			t.Errorf("got %v want %v", err, tc.want)
		}
	}
}
