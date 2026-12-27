package catalog

import "testing"

func TestRejectIncompleteGraph(t *testing.T) {
	row := []map[string]any{{"id": "example"}}
	if project(t.Context(), 1, row, row, nil, GraphCounts{}) == nil {
		t.Fatal("accepted declarations without evidence")
	}
	if project(t.Context(), 1, nil, nil, nil, GraphCounts{}) == nil {
		t.Fatal("accepted empty graph")
	}
	if project(t.Context(), 1, row, nil, []map[string]any{{"id": "a"}, {"id": "b"}, {"id": "c"}}, GraphCounts{}) == nil {
		t.Fatal("accepted too many evidence rows for single model")
	}
}
