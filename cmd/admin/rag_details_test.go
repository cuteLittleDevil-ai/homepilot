package main

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/cuteLittleDevil-ai/homepilot/internal/mishop"
)

func TestSeriesEvidenceVersions(t *testing.T) {
	dir := t.TempDir()
	const url = "https://cdn.cnbj1.fds.api.mi-img.com/detail.jpg"
	raw := []byte(`{"code":200,"data":{"product_info":{"product_id":1,"name":"开关","product_desc":"系列描述"},"goods_list":[{"goods_info":{"goods_id":77}}],"extend_info":{"desc_tabs_view":[{"name":"商品详情","tab_content":[{"plain_view":{"img":"` + url + `"}}]}]}}}`)
	h := mishop.Digest(raw)
	put := func(folder string, data []byte) {
		t.Helper()
		if err := os.MkdirAll(filepath.Join(dir, folder), 0700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, folder, h+".json"), data, 0600); err != nil {
			t.Fatal(err)
		}
	}
	put("raw", raw)
	p := ragProduct{ID: "device", Name: "开关一", Members: json.RawMessage("[]"), ShopDigest: h, GoodsID: 77}
	doc, base, err := enrichDataset([]ragProduct{p}, dir)
	if err != nil || !bytes.Contains(doc, []byte("系列描述")) {
		t.Fatal(string(doc), err)
	}
	pages := []mishop.PageText{{URL: url, ImageHash: strings.Repeat("1", 64), Text: "整页识别文本", Position: 1}}
	data, _ := json.Marshal(pages)
	put("ocr", data)
	doc, updated, err := enrichDataset([]ragProduct{p}, dir)
	if err != nil || !bytes.Contains(doc, []byte("整页识别文本")) || bytes.Equal(base, updated) {
		t.Fatal(string(doc), err)
	}
	other := p
	other.GoodsID = 78
	if _, _, err = enrichDataset([]ragProduct{p, other}, dir); err == nil {
		t.Fatal("unrelated SKU accepted")
	}
	for _, bad := range [][]byte{[]byte("[]"), bytes.ReplaceAll(data, []byte("detail.jpg"), []byte("other.jpg")), bytes.ReplaceAll(data, []byte(`"position":1`), []byte(`"position":9`))} {
		put("ocr", bad)
		if _, _, err = enrichDataset([]ragProduct{p}, dir); err == nil {
			t.Fatal("invalid page accepted")
		}
	}
	put("ocr", data)
	put("raw", append(raw, ' '))
	if _, _, err = enrichDataset([]ragProduct{p}, dir); err == nil {
		t.Fatal("tampered source accepted")
	}
}
