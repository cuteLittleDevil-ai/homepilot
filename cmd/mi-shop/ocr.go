package main

import (
	"bytes"
	"context"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/cuteLittleDevil-ai/homepilot/internal/mishop"
)

type imageReader func(context.Context, []byte) ([]byte, error)

// Only publish a page after all images succeeded. Individual successes survive a retry.
func recognize(ctx context.Context, dir string, raw []byte, fetch fetcher, referer string, read imageReader) ([]mishop.Evidence, error) {
	root := filepath.Join(dir, "ocr")
	cache := filepath.Join(root, "cache")
	if err := os.MkdirAll(cache, 0700); err != nil {
		return nil, err
	}
	var pages []mishop.PageText
	var evidence []mishop.Evidence
	seen := map[string]bool{}
	var failed int
	var last error
	for i, u := range mishop.DetailImages(raw) {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		page, err := imageText(ctx, cache, u, referer, fetch, read)
		if err != nil {
			failed++
			last = fmt.Errorf("image %d: %w", i+1, err)
			continue
		}
		page.Position = i + 1
		pages = append(pages, page)
		for _, e := range mishop.Extract(page.Text, u) {
			if !seen[e.Kind] {
				evidence = append(evidence, e)
				seen[e.Kind] = true
			}
		}
	}
	if failed > 0 {
		return nil, fmt.Errorf("%d images failed, last %w", failed, last)
	}
	if len(pages) > 0 {
		data, err := json.Marshal(pages)
		if err != nil {
			return nil, err
		}
		path := filepath.Join(root, mishop.Digest(raw)+".json")
		previous, err := os.ReadFile(path)
		switch {
		case os.IsNotExist(err):
			if err := write(path, data); err != nil {
				return nil, err
			}
		case err != nil:
			return nil, err
		case !bytes.Equal(previous, data):
			return nil, fmt.Errorf("OCR archive differs from image cache for %s", mishop.Digest(raw))
		}
	}
	return evidence, nil
}

func imageText(ctx context.Context, cache, u, referer string, fetch fetcher, read imageReader) (mishop.PageText, error) {
	var page mishop.PageText
	path := filepath.Join(cache, mishop.Digest([]byte(u))+".json")
	if data, err := os.ReadFile(path); err == nil {
		if json.Unmarshal(data, &page) != nil || page.URL != u {
			return page, fmt.Errorf("invalid cached image record")
		}
		if b, err := hex.DecodeString(page.ImageHash); err != nil || len(b) != 32 {
			return page, fmt.Errorf("invalid cached image record")
		}
		return page, nil
	} else if !os.IsNotExist(err) {
		return page, err
	}
	image, err := fetch(ctx, u, referer)
	if err != nil {
		return page, err
	}
	page.URL = u
	page.ImageHash = mishop.Digest(image)
	content := filepath.Join(cache, page.ImageHash+".txt")
	text, err := os.ReadFile(content)
	if os.IsNotExist(err) {
		text, err = read(ctx, image)
		if err == nil {
			err = write(content, text)
		}
	}
	if err != nil {
		return page, err
	}
	page.Text = strings.TrimSpace(string(text))
	data, err := json.Marshal(page)
	if err != nil {
		return page, err
	}
	return page, write(path, data)
}

func backfillOCR(ctx context.Context, dir, snapshotPath string, fetch fetcher) error {
	raw, err := os.ReadFile(snapshotPath)
	if err != nil {
		return err
	}
	var snapshot mishop.Snapshot
	if err = json.Unmarshal(raw, &snapshot); err != nil {
		return err
	}
	if len(snapshot.Items) == 0 {
		return fmt.Errorf("empty shop snapshot")
	}
	seen := map[string]bool{}
	failed := 0
	for _, item := range snapshot.Items {
		if seen[item.Digest] {
			continue
		}
		seen[item.Digest] = true
		raw, err := mishop.RawDetail(dir, item.Digest)
		if err != nil {
			return err
		}
		var detail struct {
			Data struct {
				Product struct {
					ID int64 `json:"product_id"`
				} `json:"product_info"`
			}
		}
		if json.Unmarshal(raw, &detail) != nil || detail.Data.Product.ID <= 0 {
			return fmt.Errorf("invalid product")
		}
		id := detail.Data.Product.ID
		_, err = recognize(ctx, dir, raw, fetch, mishop.BuyURL(id), vision)
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if err != nil {
			failed++
			fmt.Printf("product_id=%d error=%v\n", id, err)
		} else {
			fmt.Printf("product_id=%d images=%d\n", id, len(mishop.DetailImages(raw)))
		}
	}
	if failed > 0 {
		return fmt.Errorf("%d pages incomplete, retry -backfill", failed)
	}
	return nil
}
