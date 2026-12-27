package catalog

import (
	"errors"
	"os"
	"strings"
	"testing"
)

func TestPublishRequiresPreviewAndNote(t *testing.T) {
	for _, in := range [][2]string{{"", "test"}, {strings.Repeat("a", 64), " "}, {strings.Repeat("b", 64), strings.Repeat("x", 901)}} {
		if _, err := Publish(t.Context(), nil, in[0], in[1]); !errors.Is(err, ErrPublish) {
			t.Fatal(err)
		}
	}
}

// Only run against a disposable PostgreSQL instance. All fixtures are rolled back.
func TestIsolatedTechnicalHintsDoNotBlockProducts(t *testing.T) {
	if os.Getenv("HOMEPILOT_ISOLATED") != "1" {
		t.Skip("requires isolated PostgreSQL")
	}
	t.Chdir("../..")
	ctx := t.Context()
	db, err := Open(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	tx, err := db.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback(ctx)
	before, err := Plan(ctx, tx)
	if err != nil {
		t.Fatal(err)
	}
	_, err = tx.Exec(ctx, `insert into catalog.collection_items(batch_id,item_key,item_kind,payload,source_url,captured_at,review_status,content_hash)
 select 'miot-hints-test',k,kind,p::jsonb,'https://example.org/',now(),status,'invalid'
 from (values ('spec','device','{}','approved'),
 ('cn/spec','binding','{"Confirmed":true,"Brand":"Test","SKU":"hints-test"}','approved'),
 ('spec/1/property/1','capability','{}','pending')) as x(k,kind,p,status)`)
	if err != nil {
		t.Fatal(err)
	}
	after, err := Plan(ctx, tx)
	if err != nil {
		t.Fatal(err)
	}
	if after.Devices != before.Devices+1 || after.Capabilities != before.Capabilities || after.Waiting != before.Waiting || after.Conflict != before.Conflict {
		t.Fatalf("unexpected preview: %d products, %d declarations, conflict=%t", after.Devices, after.Capabilities, after.Conflict)
	}
}
