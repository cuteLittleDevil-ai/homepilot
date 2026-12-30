package catalog

import (
	"os"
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

// Opt in only with a local database containing synced releases. No graph writes.
func TestRAGReleasedEvidence(t *testing.T) {
	if os.Getenv("HOMEPILOT_TEST_RELEASE_READ") != "1" {
		t.Skip("requires synced local releases")
	}
	t.Chdir("../..")
	ctx := t.Context()
	db, err := Open(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	rows, err := db.Query(ctx, `select distinct on (release_id) release_id,model_id,variant_id,coalesce(retail_model,''),count(*)
 from catalog.catalog_versions join catalog.devices using(release_id)
 join catalog.device_identifiers using(release_id,variant_id)
 join catalog.device_capabilities using(release_id,spec_urn)
 where graph_status='ready' group by release_id,model_id,variant_id,retail_model
 order by release_id desc,count(*) desc,variant_id limit 2`)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	checked := 0
	for rows.Next() {
		var version int64
		var model, id, sku string
		var count int
		if err := rows.Scan(&version, &model, &id, &sku, &count); err != nil {
			t.Fatal(err)
		}
		q := GraphQuery{Route: "model", Model: strings.ToLower(model), Hybrid: []string{id}, Limit: 10}
		hits, err := CapabilityPaths(ctx, version, "unrelated-preview", q, func(string) {})
		if err != nil {
			t.Fatal(err)
		}
		found := false
		for _, hit := range hits {
			if hit["id"] != id {
				continue
			}
			found = true
			if hit["sku"] != sku || hit["hybridRank"] != nil || hit["digest"] != nil || len(hit["edges"].([]any)) != count {
				t.Fatalf("V%d returned mismatched declarations or preview metadata for %s", version, model)
			}
		}
		if !found {
			t.Fatalf("V%d missing %s", version, model)
		}
		checked++
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
	if checked == 0 {
		t.Fatal("no synced release with declarations")
	}
}
