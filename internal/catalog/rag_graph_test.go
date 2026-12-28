package catalog

import (
	"strings"
	"testing"
)

func TestRAGPreviewVersion(t *testing.T) {
	snapshot := strings.Repeat("f", 64)
	v, err := PreviewVersion(snapshot)
	if err != nil || v >= -25 {
		t.Fatal(v, err)
	}
	for _, bad := range []string{"", snapshot[:63], snapshot[:63] + "z"} {
		if _, err := PreviewVersion(bad); err == nil {
			t.Fatal("accepted invalid snapshot")
		}
	}
	if BuildRAGGraph(t.Context(), 1, snapshot, nil, nil) == nil {
		t.Fatal("accepted published version")
	}
	if BuildRAGGraph(t.Context(), v, snapshot, []byte(`[{"id":"a"}]`), []byte(`{}`)) == nil {
		t.Fatal("accepted missing digest")
	}
	if BuildRAGGraph(t.Context(), v, snapshot, []byte(`[{"id":"a","members":[{"key":"broken"}]}]`), []byte(`{"a":"v"}`)) == nil {
		t.Fatal("accepted missing declaration identity")
	}
}
