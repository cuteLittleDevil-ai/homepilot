package main

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"strings"
	"time"
)

const base = "https://miot-spec.org/miot-spec-v2/"

type source struct {
	URL      string    `json:"url"`
	Captured time.Time `json:"capturedAt"`
	Hash     string    `json:"sha256"`
}
type details struct {
	Model  string `json:"model"`
	Type   string `json:"type"`
	Source source `json:"source"`
	Edges  []edge `json:"edges"`
}
type batch struct {
	Review  string    `json:"reviewStatus"`
	Index   source    `json:"index"`
	Devices []device  `json:"devices"`
	Details []details `json:"details"`
}
type collector struct {
	dir, models string
	offline     bool
	fetch       func(context.Context, string) ([]byte, error)
}

func main() {
	var c collector
	flag.StringVar(&c.dir, "out", ".collector/miot", "local output directory")
	flag.StringVar(&c.models, "models", "", "comma-separated exact model IDs or * for every released spec")
	flag.BoolVar(&c.offline, "offline", false, "use cached sources only")
	flag.Parse()
	if flag.NArg() != 0 || c.dir == "" {
		flag.Usage()
		os.Exit(2)
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()
	client := http.Client{Timeout: 45 * time.Second}
	var next time.Time
	c.fetch = func(ctx context.Context, url string) ([]byte, error) {
		for attempt := range 3 {
			select {
			case <-ctx.Done():
				return nil, ctx.Err()
			case <-time.After(time.Until(next)):
			}
			next = time.Now().Add(time.Second)
			data, status, err := download(ctx, &client, url)
			if err == nil || attempt == 2 || (status != 0 && status < 500) {
				return data, err
			}
			next = time.Now().Add(time.Second << attempt)
		}
		return nil, errors.New("retry limit exceeded")
	}
	if err := c.run(ctx); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

func download(ctx context.Context, client *http.Client, url string) ([]byte, int, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return nil, 0, err
	}
	res, err := client.Do(req)
	if err != nil {
		return nil, 0, err
	}
	defer res.Body.Close()
	if res.StatusCode != 200 {
		return nil, res.StatusCode, fmt.Errorf("%s: %s", url, res.Status)
	}
	const limit = 32 << 20
	data, err := io.ReadAll(io.LimitReader(res.Body, limit+1))
	if len(data) > limit {
		return nil, 200, errors.New("response exceeds 32 MiB")
	}
	return data, 200, err
}

func writeFile(path string, data []byte) error {
	f, err := os.CreateTemp(filepath.Dir(path), ".partial-*")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	_, err = f.Write(data)
	if closeErr := f.Close(); err != nil {
		return err
	} else if closeErr != nil {
		return closeErr
	}
	return os.Rename(f.Name(), path)
}

func digest(data []byte) string { return fmt.Sprintf("%x", sha256.Sum256(data)) }

func (c collector) run(ctx context.Context) error {
	wanted := map[string]bool{}
	all := c.models == "*"
	if !all && c.models != "" {
		for model := range strings.SplitSeq(c.models, ",") {
			model = strings.TrimSpace(model)
			if model == "" || model == "*" {
				return errors.New("invalid -models")
			}
			wanted[model] = true
		}
	}
	cache := filepath.Join(c.dir, "raw")
	if err := os.MkdirAll(cache, 0700); err != nil {
		return err
	}
	index := filepath.Join(cache, "instances.json")
	var raw []byte
	var err error
	if c.offline {
		raw, err = os.ReadFile(index)
	} else {
		raw, err = c.fetch(ctx, base+"instances?status=all")
	}
	if err != nil {
		return err
	}
	devices, err := catalog(raw)
	if err != nil {
		return fmt.Errorf("index: %w", err)
	}
	models := map[string]bool{}
	for _, d := range devices {
		models[d.Model] = true
	}
	for model := range wanted {
		if !models[model] {
			return fmt.Errorf("unknown released model %q", model)
		}
	}
	b := batch{Review: "pending", Devices: devices, Details: []details{}}
	fetched, count := 0, 0
	for _, d := range devices {
		if !all && !wanted[d.Model] {
			continue
		}
		if err := ctx.Err(); err != nil {
			return err
		}
		url := base + "instance?type=" + d.Type
		path := filepath.Join(cache, fmt.Sprintf("%s-%d.json", digest([]byte(d.Type)), d.Timestamp))
		data, err := os.ReadFile(path)
		missing := errors.Is(err, os.ErrNotExist) && !c.offline
		if missing {
			data, err = c.fetch(ctx, url)
		}
		if err != nil {
			return fmt.Errorf("%s: %w", d.Type, err)
		}
		edges, err := parseSpec(data, d.Type)
		if err != nil {
			return fmt.Errorf("%s: %w", d.Type, err)
		}
		if missing {
			if err := writeFile(path, data); err != nil {
				return err
			}
			fetched++
		}
		stat, err := os.Stat(path)
		if err != nil {
			return err
		}
		b.Details = append(b.Details, details{d.Model, d.Type, source{url, stat.ModTime().UTC(), digest(data)}, edges})
		count += len(edges)
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	if !c.offline {
		if err := writeFile(index, raw); err != nil {
			return err
		}
	}
	info, err := os.Stat(index)
	if err != nil {
		return err
	}
	b.Index = source{base + "instances?status=all", info.ModTime().UTC(), digest(raw)}
	output, err := json.Marshal(b)
	if err != nil {
		return err
	}
	path := filepath.Join(c.dir, "snapshot.json")
	if err := writeFile(path, output); err != nil {
		return err
	}
	fmt.Printf("models=%d released=%d details=%d fetched=%d edges=%d pending=%s\n", len(models), len(devices), len(b.Details), fetched, count, path)
	return nil
}
