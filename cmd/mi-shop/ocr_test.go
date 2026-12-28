package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/cuteLittleDevil-ai/homepilot/internal/mishop"
)

func TestFullOCRResume(t *testing.T) {
	dir := t.TempDir()
	urls := []string{"one", "two", "three", "four", "five", "six", "one", "mirror"}
	var parts []string
	for _, u := range urls {
		parts = append(parts, fmt.Sprintf(`{"plain_view":{"img":"//cdn.cnbj1.fds.api.mi-img.com/%s"}}`, u))
	}
	raw := []byte(`{"code":200,"data":{"product_info":{"product_id":1,"name":"系列","product_desc":"<b>静态</b> &amp; 动态"},"extend_info":{"desc_tabs_view":[{"name":"商品详情","tab_content":[` + strings.Join(parts, ",") + `]}]}}}`)
	h := mishop.Digest(raw)
	if err := os.Mkdir(filepath.Join(dir, "raw"), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "raw", h+".json"), raw, 0600); err != nil {
		t.Fatal(err)
	}
	downloads, reads := 0, 0
	fetch := func(_ context.Context, u, _ string) ([]byte, error) {
		downloads++
		if filepath.Base(u) == "mirror" {
			return []byte("one"), nil
		}
		return []byte(filepath.Base(u)), nil
	}
	read := func(_ context.Context, image []byte) ([]byte, error) {
		reads++
		if string(image) == "two" && reads == 2 {
			return nil, errors.New("Vision unavailable")
		}
		if string(image) == "one" {
			return []byte("产品型号 XMQBKG04LM 无线连接 蓝牙 需搭配蓝牙网关"), nil
		}
		return image, nil
	}
	run := func() ([]mishop.Evidence, error) {
		return recognize(t.Context(), dir, raw, fetch, mishop.BuyURL(1), read)
	}
	if _, err := run(); err == nil {
		t.Fatal("failed image was not reported")
	}
	detail, err := mishop.ReadDetail(dir, h)
	if err != nil || len(detail.Pages) != 1 || detail.Pages[0].Text != "静态 & 动态" {
		t.Fatal("partial OCR leaked", detail, err)
	}
	evidence, err := run()
	if err != nil || len(evidence) != 3 {
		t.Fatal(evidence, err)
	}
	detail, err = mishop.ReadDetail(dir, h)
	if err != nil || len(detail.Pages) != 9 || detail.Pages[6].Text != "six" || detail.Pages[6].Position != 6 || detail.Pages[8].ImageHash != detail.Pages[1].ImageHash {
		t.Fatal(detail, err)
	}
	if _, err = run(); err != nil || downloads != 8 || reads != 7 {
		t.Fatal(downloads, reads, err)
	}
}

func TestBackfillValidatedSnapshot(t *testing.T) {
	dir := t.TempDir()
	fetch := func(context.Context, string, string) ([]byte, error) { t.Fatal("unexpected download"); return nil, nil }
	for _, s := range []string{"{}", `{"items":[{"sha256":"../../raw"}]}`, `{"items":[{"sha256":"` + strings.Repeat("a", 64) + `"}]}`} {
		if err := os.WriteFile(filepath.Join(dir, "snapshot.json"), []byte(s), 0600); err != nil {
			t.Fatal(err)
		}
		if err := backfillOCR(t.Context(), dir, filepath.Join(dir, "snapshot.json"), fetch); err == nil {
			t.Fatal("accepted", s)
		}
	}
}

func TestImageCacheRejectsCorruption(t *testing.T) {
	dir := t.TempDir()
	u := "https://cdn.cnbj1.fds.api.mi-img.com/a"
	record, _ := json.Marshal(mishop.PageText{URL: u, ImageHash: strings.Repeat("z", 64)})
	if err := os.WriteFile(filepath.Join(dir, mishop.Digest([]byte(u))+".json"), record, 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := imageText(t.Context(), dir, u, "", nil, nil); err == nil {
		t.Fatal("corrupt cache accepted")
	}
}
