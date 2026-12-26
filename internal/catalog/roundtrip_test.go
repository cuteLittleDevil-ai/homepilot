package catalog

import (
	"os"
	"testing"
)

// This opt-in test only reads published versions in the isolated stack.
// Seed at least two versions to exercise historical graph selection.
func TestIsolatedGraphVersions(t *testing.T) {
	if os.Getenv("HOMEPILOT_ISOLATED") != "1" {
		t.Skip("requires isolated, seeded test databases")
	}
	t.Chdir("../..")
	ctx := t.Context()
	db, err := Open(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	rows, err := db.Query(ctx, `select i.release_id,i.variant_id,i.raw_value,i.spec_urn,count(*)
 from catalog.catalog_versions v join catalog.device_identifiers i using(release_id)
 join catalog.device_capabilities c using(release_id,spec_urn)
 where v.graph_status='ready' group by 1,2,3,4`)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	versions := map[int64]bool{}
	for rows.Next() {
		var id int64
		var variant, model, spec string
		var count int
		if err := rows.Scan(&id, &variant, &model, &spec, &count); err != nil {
			t.Fatal(err)
		}
		g, err := ReadGraph(ctx, id, variant)
		if err != nil {
			t.Fatal(err)
		}
		members, ok := g["members"].([]any)
		if !ok || g["model"] != model || g["spec"] != spec || len(members) != count {
			t.Fatalf("mismatched version %d, model %s", id, model)
		}
		for _, m := range members {
			if m.(map[string]any)["url"] != origin+"instance?type="+spec {
				t.Fatal("missing or mismatched source")
			}
		}
		versions[id] = true
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
	if len(versions) < 2 {
		t.Fatal("expected at least two synced versions")
	}
	if g, err := ReadGraph(ctx, -1, "missing"); err != nil || g != nil {
		t.Fatal("unexpected graph for missing version", err)
	}
}
