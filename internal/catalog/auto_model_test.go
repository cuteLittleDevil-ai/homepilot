package catalog

import (
	"os"
	"testing"

	"github.com/cuteLittleDevil-ai/homepilot/internal/community"
	"github.com/cuteLittleDevil-ai/homepilot/internal/mishop"
)

func TestPickModel(t *testing.T) {
	names := community.Names{
		"test.switch.white":   {Name: "小米智能开关2（单开）", Description: "单开白色"},
		"test.switch.grey":    {Name: "小米智能开关2（单开）", Description: "单开灰色"},
		"test.switch.pro":     {Name: "小米智能开关2 Pro（单开）"},
		"test.switch.wrong":   {Name: "小米智能开关（三开）"},
		"test.switch.missing": {Name: "小米智能开关2（双开）"},
	}
	idx := community.NewIndex([]community.Entry{{Name: "Switch (2 Gang)", SKUs: []string{"XMS01BXS"}, Models: []string{"test.switch.wrong"}}})
	local := map[string]bool{"test.switch.white/switch": true, "test.switch.grey/switch": true, "test.switch.pro/switch": true, "test.switch.wrong/switch": true}
	for _, tc := range []struct{ name, sku, want string }{
		{"小米智能开关2 单开 白色", "", "test.switch.white"},
		{"小米智能开关2（单开）深空灰", "", "test.switch.grey"},
		{"小米智能开关2（单开）", "", ""},
		{"小米智能开关2 Pro（单开）白色", "", "test.switch.pro"},
		{"小米智能开关2 单开 白色", "XMS01BXS", ""},
		{"小米智能开关（三开）", "", ""},
		{"小米智能开关2（双开）", "", ""},
		{"小米智能开关", "", ""},
		{"", "", ""},
	} {
		m, ok := PickModel(names, idx, mishop.Item{Name: tc.name, Category: "switch"}, tc.sku, local)
		if ok != (tc.want != "") || m.Model != tc.want {
			t.Errorf("%+v got %v %v", tc, m, ok)
		}
	}
}

// Uses synthetic goods and transaction rollback, never changes existing links.
func TestModelUnlink(t *testing.T) {
	if os.Getenv("HOMEPILOT_MODEL_TEST") != "1" {
		t.Skip("requires local catalog and product name cache")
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
	const id = 910000000000001
	const shop = "mi-shop-910000000000001"
	const model = "isa.magnet.dw2hl"
	var count int
	check := func(want int) {
		if err := tx.QueryRow(ctx, `select count(*) from catalog.collection_items where batch_id=$1 and item_kind='auto_model' and review_status='pending' and payload->>'model'=$2`, shop, model).Scan(&count); err != nil || count != want {
			t.Fatalf("active=%d want=%d: %v", count, want, err)
		}
	}
	sync := func() {
		if _, err := SyncModels(ctx, tx, []mishop.Item{{GoodsID: id, Name: "小米门窗传感器2 白色", Category: "magnet-sensor"}}); err != nil {
			t.Fatal(err)
		}
	}
	check(0)
	sync()
	sync()
	check(1)
	if err := Unlink(ctx, tx, id, "wrong", ""); err != ErrConflict {
		t.Fatal(err)
	}
	check(1)
	if err := Unlink(ctx, tx, id, model, ""); err != nil {
		t.Fatal(err)
	}
	sync()
	check(0)
	if err := Unlink(ctx, tx, id, model, ""); err != ErrConflict {
		t.Fatal(err)
	}
	if err := Unlink(ctx, tx, 0, "", ""); err != ErrDecision {
		t.Fatal(err)
	}
	_, err = tx.Exec(ctx, `insert into catalog.collection_items(batch_id,item_key,item_kind,payload,source_url,captured_at,content_hash,review_status)
 values ('mi-shop-910000000000002','link','shop_link','{"Batch":"autolink-test"}','https://example.org',now(),'test','approved'),
 ('autolink-test','spec','device','{"model":"test.device"}','https://example.org',now(),'test','approved')`)
	if err != nil {
		t.Fatal(err)
	}
	if err = Unlink(ctx, tx, id+1, "test.device", "autolink-test"); err != ErrConflict {
		t.Fatal(err)
	}
	var status string
	if err = tx.QueryRow(ctx, `select review_status from catalog.collection_items where batch_id='mi-shop-910000000000002'`).Scan(&status); err != nil || status != "approved" {
		t.Fatalf("partial removal: %v %s", err, status)
	}
	_, err = tx.Exec(ctx, `insert into catalog.collection_items(batch_id,item_key,item_kind,payload,source_url,captured_at,content_hash,review_status) values('autolink-test','cn/spec','binding','{}','https://example.org',now(),'test','approved')`)
	if err != nil {
		t.Fatal(err)
	}
	if err = Unlink(ctx, tx, id+1, "test.device", "autolink-test"); err != nil {
		t.Fatal(err)
	}
	if err = tx.QueryRow(ctx, `select count(*) from catalog.collection_items where batch_id in ('mi-shop-910000000000002','autolink-test') and review_status='revoked'`).Scan(&count); err != nil || count != 2 {
		t.Fatalf("revoked=%d %v", count, err)
	}
}
