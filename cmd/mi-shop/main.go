package main

import (
	"bytes"
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/cuteLittleDevil-ai/homepilot/internal/mishop"
)

const defaults = "智能开关,吸顶灯,人体传感器,人在传感器,中枢网关,智能插座,门窗传感器,温湿度计,智能门锁,智能摄像机,智能窗帘,台灯,夜灯,空气净化器,加湿器,扫拖机器人,净水器,电饭煲,空调,冰箱,洗衣机"

type options struct {
	ocr                bool
	out, keywords, ids string
	limit              int
}
type fetcher func(context.Context, string, string) ([]byte, error)

func main() {
	var o options
	flag.StringVar(&o.out, "out", mishop.DefaultDir, "snapshot directory")
	flag.StringVar(&o.keywords, "keywords", "", "comma-separated store searches (default "+defaults+")")
	flag.StringVar(&o.ids, "ids", "", "comma-separated Xiaomi product_id values instead of search")
	flag.IntVar(&o.limit, "limit", 3, "maximum products per keyword on first results page (1-20)")
	flag.BoolVar(&o.ocr, "ocr", false, "read detail images with the optional local Vision helper")
	var backfill string
	flag.Func("backfill", "populate OCR cache for the given snapshot file without changing it", func(path string) error {
		if strings.TrimSpace(path) == "" {
			return fmt.Errorf("snapshot path required")
		}
		backfill = path
		return nil
	})
	flag.Parse()
	if flag.NArg() != 0 {
		flag.Usage()
		os.Exit(2)
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()
	client := &http.Client{Timeout: 25 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	var next time.Time
	fetch := func(ctx context.Context, endpoint, referer string) ([]byte, error) {
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-time.After(time.Until(next)):
		}
		next = time.Now().Add(time.Second)
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
		if err != nil {
			return nil, err
		}
		req.Header.Set("Referer", referer)
		req.Header.Set("User-Agent", "HomePilot/1.0")
		res, err := client.Do(req)
		if err != nil {
			return nil, err
		}
		defer res.Body.Close()
		if res.StatusCode != 200 {
			return nil, fmt.Errorf("store HTTP %d", res.StatusCode)
		}
		const maxBytes = 8 << 20
		raw, err := io.ReadAll(io.LimitReader(res.Body, maxBytes+1))
		if len(raw) > maxBytes {
			return nil, fmt.Errorf("response exceeds 8 MiB")
		}
		return raw, err
	}
	var err error
	if backfill != "" {
		if o.ids != "" || o.keywords != "" || !o.ocr || strings.TrimSpace(o.out) == "" {
			err = fmt.Errorf("use -backfill with -ocr and a snapshot directory, without -ids or -keywords")
		} else {
			err = backfillOCR(ctx, o.out, backfill, fetch)
		}
	} else {
		err = collect(ctx, o, fetch)
	}
	if err != nil {
		slog.Error("mi-shop failed", "error", err)
		os.Exit(1)
	}
}

func collect(ctx context.Context, o options, fetch fetcher) error {
	if strings.TrimSpace(o.out) == "" || o.limit < 1 || o.limit > 20 || (o.ids != "" && o.keywords != "") {
		return fmt.Errorf("check -out, -limit (1-20), and choose either -ids or -keywords")
	}
	defaultSearch := o.ids == "" && o.keywords == ""
	var ids []int64
	terms := map[int64]string{}
	add := func(id int64, k string) {
		if _, exists := terms[id]; !exists {
			ids = append(ids, id)
			terms[id] = k
		}
	}
	if o.ids != "" {
		for _, value := range strings.Split(o.ids, ",") {
			id, err := strconv.ParseInt(strings.TrimSpace(value), 10, 64)
			if err != nil || id <= 0 {
				return fmt.Errorf("invalid product_id %q", value)
			}
			add(id, "")
		}
	} else {
		if o.keywords == "" {
			o.keywords = defaults
		}
		keys := strings.Split(o.keywords, ",")
		for i, k := range keys {
			keys[i] = strings.TrimSpace(k)
			if keys[i] == "" || len(keys[i]) > 150 {
				return fmt.Errorf("invalid keyword")
			}
		}
		for _, k := range keys {
			q := url.QueryEscape(k)
			raw, err := fetch(ctx, "https://api2.order.mi.com/search/index?query="+q+"&page_index=1&page_size=20&filter_tag=0&main_sort=0&callback=__jp0", "https://www.mi.com/shop/search?keyword="+q)
			if err != nil {
				return fmt.Errorf("search %q: %w", k, err)
			}
			found, err := mishop.Search(raw, k, o.limit)
			if err != nil {
				return fmt.Errorf("search %q: %w", k, err)
			}
			for _, id := range found {
				add(id, k)
			}
		}
	}
	dir := filepath.Join(o.out, "raw")
	if err := os.MkdirAll(dir, 0700); err != nil {
		return err
	}
	var snapshot mishop.Snapshot
	seen := map[int64]mishop.Item{}
	priced := 0
	products := 0
	for _, id := range ids {
		raw, err := fetch(ctx, mishop.SourceURL(id), mishop.BuyURL(id))
		if err != nil {
			return fmt.Errorf("product %d: %w", id, err)
		}
		items, err := mishop.Parse(raw, id, terms[id], time.Now().UTC())
		if err != nil {
			return fmt.Errorf("product %d: %w", id, err)
		}
		if err := write(filepath.Join(dir, items[0].Digest+".json"), raw); err != nil {
			return err
		}
		if o.ocr {
			evidence, err := recognize(ctx, o.out, raw, fetch, mishop.BuyURL(id), vision)
			if err != nil {
				return fmt.Errorf("product %d OCR: %w", id, err)
			}
			for i := range items {
				items[i].Evidence = evidence
			}
		}
		for _, item := range items {
			if prev, ok := seen[item.GoodsID]; ok {
				if prev.Name != item.Name || !samePrice(prev.Price, item.Price) || !samePrice(prev.MarketPrice, item.MarketPrice) {
					return fmt.Errorf("conflicting goods_id %d", item.GoodsID)
				}
				continue
			}
			seen[item.GoodsID] = item
			if item.Price != nil {
				priced++
			}
			snapshot.Items = append(snapshot.Items, item)
		}
		fmt.Printf("product_id=%d variants=%d\n", id, len(items))
		products++
		// Keep all variants of the last product together.
		if defaultSearch && len(snapshot.Items) >= 100 {
			break
		}
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	if priced == 0 {
		return fmt.Errorf("no store prices found, previous snapshot retained")
	}
	snapshot.Captured = time.Now().UTC()
	data, err := json.MarshalIndent(snapshot, "", "  ")
	if err != nil {
		return err
	}
	path := filepath.Join(o.out, "snapshot.json")
	if err := write(path, data); err != nil {
		return err
	}
	fmt.Printf("products=%d variants=%d priced=%d snapshot=%s\n", products, len(snapshot.Items), priced, path)
	return nil
}

func samePrice(a, b *int64) bool { return a == b || a != nil && b != nil && *a == *b }

func write(path string, data []byte) error {
	f, err := os.CreateTemp(filepath.Dir(path), ".partial-*")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	_, err = f.Write(data)
	if closeErr := f.Close(); err == nil {
		err = closeErr
	}
	if err != nil {
		return err
	}
	return os.Rename(f.Name(), path)
}

func vision(ctx context.Context, image []byte) ([]byte, error) {
	path, err := os.Executable()
	if err != nil {
		return nil, err
	}
	timeout, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	cmd := exec.CommandContext(timeout, filepath.Join(filepath.Dir(path), "mi-shop-ocr"))
	cmd.Stdin = bytes.NewReader(image)
	return cmd.Output()
}
