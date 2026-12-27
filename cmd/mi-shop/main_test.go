package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/cuteLittleDevil-ai/homepilot/internal/mishop"
)

func TestCollectorSnapshot(t *testing.T) {
	dir := t.TempDir()
	opt := options{out: dir, keywords: "开关", limit: 2}
	raw := `{"code":200,"data":{"product_info":{"product_id":5,"name":"智能开关"},"goods_list":[{"goods_info":{"name":"开关","goods_id":7,"product_id":5,"price":"29.99"}}]}}`
	fetch := func(_ context.Context, u, _ string) ([]byte, error) {
		if strings.Contains(u, "/search/index?") {
			return []byte(`__jp0({"code":200,"data":{"pc_list":[{"product_id":"5","commodity_list":[{"name":"开关"}]}]}});`), nil
		}
		if u != mishop.SourceURL(5) {
			return nil, errors.New("detail unavailable")
		}
		return []byte(raw), nil
	}
	if err := collect(t.Context(), opt, fetch); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, "snapshot.json")
	previous, err := os.ReadFile(path)
	var s mishop.Snapshot
	if err != nil || json.Unmarshal(previous, &s) != nil || len(s.Items) != 1 || *s.Items[0].Price != 2999 {
		t.Fatal(err, s)
	}
	if b, err := os.ReadFile(filepath.Join(dir, "raw", s.Items[0].Digest+".json")); err != nil || string(b) != raw {
		t.Fatal("missing evidence")
	}
	for _, bad := range []options{{out: dir, limit: 0}, {out: dir, ids: "5,bad", limit: 1}, {out: dir, ids: "5", keywords: "开关", limit: 1}, {out: dir, ids: "5,6", limit: 1}} {
		if collect(t.Context(), bad, fetch) == nil {
			t.Fatal("accepted", bad)
		}
	}
	raw = strings.Replace(raw, "29.99", "", 1)
	if collect(t.Context(), opt, fetch) == nil {
		t.Fatal("missing prices")
	}
	if now, err := os.ReadFile(path); err != nil || string(now) != string(previous) {
		t.Fatal("previous snapshot changed")
	}
}

func TestDefaultCollectionStopsAfterWholeProduct(t *testing.T) {
	for _, keywords := range []string{"", "开关"} {
		t.Run("keywords="+keywords, func(t *testing.T) {
			dir := t.TempDir()
			calls := 0
			fetch := func(_ context.Context, endpoint, _ string) ([]byte, error) {
				u, _ := url.Parse(endpoint)
				if u.Path == "/search/index" {
					k := u.Query().Get("query")
					var products []string
					for id := 1; id <= 3; id++ {
						products = append(products, fmt.Sprintf(`{"product_id":"%d","commodity_list":[{"name":%q}]}`, id, k))
					}
					return []byte(`__jp0({"code":200,"data":{"pc_list":[` + strings.Join(products, ",") + `]}});`), nil
				}
				calls++
				var goods []string
				for i := 0; i < 51; i++ {
					goods = append(goods, fmt.Sprintf(`{"goods_info":{"product_id":%d,"goods_id":%d,"name":"智能开关","price":"10"}}`, calls, calls*100+i))
				}
				return []byte(fmt.Sprintf(`{"code":200,"data":{"product_info":{"product_id":%d,"name":"智能开关"},"goods_list":[%s]}}`, calls, strings.Join(goods, ","))), nil
			}
			if err := collect(t.Context(), options{out: dir, keywords: keywords, limit: 3}, fetch); err != nil {
				t.Fatal(err)
			}
			want := 2
			if keywords != "" {
				want = 3
			}
			b, err := os.ReadFile(filepath.Join(dir, "snapshot.json"))
			var s mishop.Snapshot
			if err != nil || json.Unmarshal(b, &s) != nil || calls != want || len(s.Items) != 51*want {
				t.Fatalf("calls=%d items=%d err=%v", calls, len(s.Items), err)
			}
		})
	}
}
