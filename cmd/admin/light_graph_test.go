package main

import (
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestLightGraphEvidence(t *testing.T) {
	dir := t.TempDir()
	write := func(name, content string) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(dir, name), []byte(content), 0600); err != nil {
			t.Fatal(err)
		}
	}
	const graph = `<graphml xmlns="http://graphml.graphdrawing.org/xmlns">
 <key id="s" attr.name="source_id"/><key id="k" attr.name="keywords"/><key id="w" attr.name="weight"/>
 <graph edgedefault="undirected">
 <node id="门"><data key="s">a</data></node><node id="灯"/>
 <edge source="灯" target="门"><data key="s">b&lt;SEP&gt;a</data><data key="k">联动</data><data key="w">2.5</data></edge>
 </graph></graphml>`
	const chunks = `{"a":{"full_doc_id":"1","file_path":"1","content":"开门"},"b":{"full_doc_id":"2","file_path":"2","content":"亮灯"}}`
	products := []ragProduct{{ID: "1", Name: "门锁"}, {ID: "2", Name: "灯具"}}
	write("graph_chunk_entity_relation.graphml", graph)
	write("kv_store_text_chunks.json", chunks)
	view, err := readLightView(dir, products)
	if err != nil {
		t.Fatal(err)
	}
	if len(view.Nodes) != 2 || len(view.Edges) != 1 || view.Edges[0].Kind != "联动" || view.Edges[0].Weight != 2.5 || strings.Join(view.Edges[0].Chunks, ",") != "b,a" || view.Sources["b"].Name != "灯具" || view.Sources["b"].Text != "亮灯" || len(view.Nodes[1].Chunks) != 0 {
		t.Fatalf("incorrect provenance: %+v", view)
	}
	write("versions.json", `{"1":"v1","2":"v2"}`)
	for _, bad := range []string{`{}`, `{"1":{"status":"processed"},"2":{"status":"failed"}}`} {
		write("kv_store_doc_status.json", bad)
		if _, err := readLightExport(dir); err == nil {
			t.Fatal("accepted incomplete graph")
		}
	}
	write("kv_store_doc_status.json", `{"1":{"status":"processed"},"2":{"status":"processed"}}`)
	if exported, err := readLightExport(dir); err != nil || len(exported.Edges) != 1 {
		t.Fatal("cannot export historical graph", err)
	}
	if _, err := readLightView(dir, products[:1]); err == nil {
		t.Fatal("accepted unknown product")
	}
	for _, bad := range []string{"{}", strings.Replace(chunks, `"file_path":"1"`, `"file_path":"2"`, 1)} {
		write("kv_store_text_chunks.json", bad)
		if _, err := readLightView(dir, products); err == nil {
			t.Fatal("accepted missing or mismatched chunk")
		}
	}
	write("kv_store_text_chunks.json", chunks)
	for _, bad := range []string{strings.Replace(graph, "2.5", "NaN", 1), "<graphml>", "<graphml/>", strings.Replace(graph, `target="门"`, `target="missing"`, 1)} {
		write("graph_chunk_entity_relation.graphml", bad)
		if _, err := readLightView(dir, products); err == nil {
			t.Fatal("accepted invalid graph")
		}
	}
}

func TestLightGraphSnapshot(t *testing.T) {
	h := server{}.routes("127.0.0.1:8090")
	for snapshot, want := range map[string]int{"": 400, "../trial": 400, strings.Repeat("b", 64): 404} {
		w := httptest.NewRecorder()
		h.ServeHTTP(w, httptest.NewRequest("GET", "http://127.0.0.1:8090/api/rag/light/graph?snapshot="+snapshot, nil))
		if w.Code != want {
			t.Fatalf("snapshot %q: got %d", snapshot, w.Code)
		}
	}
}
