package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"github.com/cuteLittleDevil-ai/homepilot/internal/miot"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const urn = "urn:miot-spec-v2:device:switch:001:test:1"
const entry = `{"model":"test.switch","status":"released","version":1,"ts":10,"type":"` + urn + `"}`
const indexData = `{"instances":[` + entry + `,` + entry + `,{"status":"debug"},{"status":"preview"}]}`
const service = `{"iid":2,"type":"urn:xiaomi-spec:service:switch:001","properties":[{"iid":1,"type":"urn:xiaomi-spec:property:on:001","access":["read","write"],"format":"bool"}],"events":[{"iid":1,"type":"urn:miot-spec-v2:event:click:001"}],"actions":[{"iid":1,"type":"urn:miot-spec-v2:action:toggle:001"}]}`

var spec = `{"type":"` + urn + `","services":[` + service + `,` + strings.Replace(service, `"iid":2`, `"iid":3`, 1) + `]}`

func TestCatalog(t *testing.T) {
	second := strings.ReplaceAll(strings.Replace(entry, "test:1", "test:2", 1), `"version":1`, `"version":2`)
	ds, err := miot.Catalog([]byte(strings.Replace(indexData, entry, second, 1)))
	if err != nil || len(ds) != 2 || ds[0].Version != 1 || ds[1].Version != 2 {
		t.Fatalf("%+v %v", ds, err)
	}
	for _, bad := range []string{"{", "{}", strings.Replace(indexData, "test.switch", "another", 1), strings.Replace(indexData, urn, "invalid", 1)} {
		if _, err := miot.Catalog([]byte(bad)); err == nil {
			t.Errorf("accepted %s", bad)
		}
	}
}

func TestInvalidSpec(t *testing.T) {
	for _, bad := range []string{"{}", strings.Replace(spec, urn, "wrong", 1), strings.Replace(spec, `"iid":3`, `"iid":2`, 1), strings.Replace(spec, "property:on", "action:on", 1)} {
		if _, err := miot.ParseSpec([]byte(bad), urn); err == nil {
			t.Errorf("accepted %s", bad)
		}
	}
}

func TestCollection(t *testing.T) {
	dir := t.TempDir()
	idx := indexData
	hits := 0
	c := collector{dir: dir, models: "test.switch", fetch: func(_ context.Context, url string) ([]byte, error) {
		switch url {
		case base + "instances?status=all":
			return []byte(idx), nil
		case base + "instance?type=" + urn:
			hits++
			return []byte(spec), nil
		default:
			t.Fatal(url)
			return nil, nil
		}
	}}
	run := func() {
		t.Helper()
		if err := c.run(t.Context()); err != nil {
			t.Fatal(err)
		}
	}
	read := func() []byte {
		t.Helper()
		b, err := os.ReadFile(filepath.Join(dir, "snapshot.json"))
		if err != nil {
			t.Fatal(err)
		}
		return b
	}
	run()
	run()
	if hits != 1 {
		t.Fatal(hits)
	}
	var b miot.Batch
	before := read()
	if err := json.Unmarshal(before, &b); err != nil {
		t.Fatal(err)
	}
	if len(b.Devices) != 1 || b.Review != "pending" || len(b.Details) != 1 {
		t.Fatal(b)
	}
	e := b.Details[0].Edges
	if len(e) != 6 || e[0].SIID != 2 || e[3].SIID != 3 || e[0].Access[1] != "write" || e[1].MemberKind != "event" || e[2].MemberKind != "action" {
		t.Fatal(e)
	}
	c.offline = true
	run()
	if !bytes.Equal(before, read()) || hits != 1 {
		t.Fatal("offline replay changed snapshot")
	}
	for _, id := range []string{"unknown", "a,", "*,b"} {
		c.models = id
		if c.run(t.Context()) == nil {
			t.Fatal(id)
		}
	}
	c.models = "*"
	c.offline = false
	idx = strings.ReplaceAll(idx, `"ts":10`, `"ts":11`)
	run()
	if hits != 2 {
		t.Fatal("changed spec not fetched")
	}
	before = read()
	idx = strings.ReplaceAll(idx, `"ts":11`, `"ts":12`)
	c.fetch = func(_ context.Context, url string) ([]byte, error) {
		if strings.Contains(url, "instances?") {
			return []byte(idx), nil
		}
		return nil, errors.New("interrupted")
	}
	if c.run(t.Context()) == nil || !bytes.Equal(before, read()) {
		t.Fatal("failed refresh replaced snapshot")
	}
	c.offline = true
	c.fetch = nil
	run()
	if !bytes.Equal(before, read()) {
		t.Fatal("failed refresh changed replay")
	}
	c.dir = t.TempDir()
	if c.run(t.Context()) == nil {
		t.Fatal("empty offline cache accepted")
	}
}
