package main

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/cuteLittleDevil-ai/homepilot/internal/catalog"
)

func TestLightExportRetry(t *testing.T) {
	root := t.TempDir()
	snapshot := strings.Repeat("a", 64)
	dir := filepath.Join(root, snapshot)
	if err := os.Mkdir(dir, 0700); err != nil {
		t.Fatal(err)
	}
	put := func(file, content string) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(dir, file), []byte(content), 0600); err != nil {
			t.Fatal(err)
		}
	}
	const graph = `<graphml><key id="w" attr.name="weight"/><graph><node id="灯"/><node id="房间"/><edge source="灯" target="房间"><data key="w">3.5</data></edge></graph></graphml>`
	put("graph_chunk_entity_relation.graphml", graph)
	put("kv_store_doc_status.json", `{"1":{"status":"processed"}}`)
	put("kv_store_text_chunks.json", "{}")
	calls := 0
	synced := map[string]time.Time{}
	var first string
	write := func(_ context.Context, s, revision string, _ time.Time, nodes, edges []map[string]any) error {
		calls++
		if s != snapshot || len(nodes) != 2 || nodes[0]["name"] != "灯" || len(edges) != 1 || edges[0]["weight"] != 3.5 {
			t.Fatal("invalid snapshot", s, nodes, edges)
		}
		switch calls {
		case 1:
			first = revision
			return errors.New("offline")
		case 2:
			if first != revision {
				t.Fatal("retry changed revision")
			}
		case 3:
			if first == revision {
				t.Fatal("new graph did not change revision")
			}
		default:
			t.Fatal("duplicate sync")
		}
		return nil
	}
	scan := func(want int) {
		t.Helper()
		syncLightExports(t.Context(), root, synced, write)
		if calls != want {
			t.Fatalf("calls %d want %d", calls, want)
		}
	}
	scan(0)
	put("versions.json", `{"1":"v"}`)
	scan(1)
	scan(2)
	scan(2)
	put("graph_chunk_entity_relation.graphml", strings.ReplaceAll(graph, "房间", "卧室"))
	future := time.Now().Add(time.Minute)
	stamp := func(file string, at time.Time) {
		if err := os.Chtimes(filepath.Join(dir, file), at, at); err != nil {
			t.Fatal(err)
		}
	}
	stamp("graph_chunk_entity_relation.graphml", future)
	scan(2)
	clear(synced)
	scan(2)
	stamp("versions.json", future.Add(time.Second))
	scan(3)
}

func TestLightExportReplay(t *testing.T) {
	if os.Getenv("HOMEPILOT_TEST_LIGHT_REPLAY") != "1" {
		t.Skip("requires initialized local homepilot-light and complete local snapshots")
	}
	t.Chdir("../..")
	for range 2 {
		synced := map[string]time.Time{}
		syncLightExports(t.Context(), ".rag/light", synced, catalog.SyncLight)
		if len(synced) == 0 {
			t.Fatal("no snapshots synced")
		}
	}
}
