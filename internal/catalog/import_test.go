package catalog

import (
	"encoding/json"
	"github.com/cuteLittleDevil-ai/homepilot/internal/miot"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestReadSnapshot(t *testing.T) {
	dir := t.TempDir()
	write := func(name string, data []byte) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(dir, name), data, 0600); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.Mkdir(filepath.Join(dir, "raw"), 0700); err != nil {
		t.Fatal(err)
	}
	const urn = "urn:miot-spec-v2:device:test:001:x:1"
	raw := []byte(`{"instances":[{"type":"` + urn + `","model":"test","status":"released","ts":1,"version":1}]}`)
	spec := []byte(`{"type":"` + urn + `","services":[{"type":"urn:miot-spec-v2:service:test:01","iid":2,"properties":[{"iid":1,"type":"urn:miot-spec-v2:property:on:01","access":[]}]}]}`)
	write("raw/instances.json", raw)
	write("raw/"+hash([]byte(urn))+"-1.json", spec)
	devices, err := miot.Catalog(raw)
	if err != nil {
		t.Fatal(err)
	}
	edges, err := miot.ParseSpec(spec, urn)
	if err != nil {
		t.Fatal(err)
	}
	detail := miot.Details{Type: urn, Model: "test", Edges: edges, Source: miot.Source{URL: origin + "instance?type=" + urn, Hash: hash(spec), Captured: time.Now()}}
	b := miot.Batch{Review: "pending", Index: miot.Source{URL: origin + "instances?status=all", Hash: hash(raw), Captured: time.Now()}, Devices: devices, Details: []miot.Details{detail}}
	save := func() { data, _ := json.Marshal(b); write("snapshot.json", data) }
	save()
	rows, err := ReadSnapshot(dir)
	if err != nil || len(rows) != 2 || rows[1].Key != urn+"/2/property/1" {
		t.Fatal(err, rows)
	}
	for _, change := range []func(){func() { b.Details[0].Edges[0].IID++ }, func() { b.Details[0].Edges[0].IID--; b.Details = append(b.Details, detail) }, func() { b.Details = nil; b.Index.Hash = "invalid" }} {
		change()
		save()
		if _, err := ReadSnapshot(dir); err == nil {
			t.Fatal("accepted invalid snapshot")
		}
	}
}
