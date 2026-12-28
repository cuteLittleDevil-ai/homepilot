package catalog

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/cuteLittleDevil-ai/homepilot/internal/mishop"
)

func TestCollectionLifecycle(t *testing.T) {
	if os.Getenv("HOMEPILOT_MODEL_TEST") != "1" {
		t.Skip("requires local catalog and model cache")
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
	dir := t.TempDir()
	raw := []byte(`{"code":200,"data":{"product_info":{"product_id":99,"name":"小米门窗传感器2"},"goods_list":[{"goods_info":{"product_id":99,"goods_id":910000000000009,"name":"小米门窗传感器2 白色","price":"49"}}]}}`)
	if err = os.Mkdir(filepath.Join(dir, "raw"), 0700); err != nil {
		t.Fatal(err)
	}
	if err = os.WriteFile(filepath.Join(dir, "raw", mishop.Digest(raw)+".json"), raw, 0600); err != nil {
		t.Fatal(err)
	}
	items, err := mishop.Parse(raw, 99, "", time.Now())
	if err != nil {
		t.Fatal(err)
	}
	item := items[0]
	bad := item
	bad.GoodsID++
	if _, err = SyncCollection(ctx, tx, dir, []mishop.Item{item, bad}); err == nil {
		t.Fatal("wrong goods accepted")
	}
	report, err := SyncCollection(ctx, tx, dir, items)
	if err != nil || report.NewProducts != 1 {
		t.Fatalf("admit %+v %v", report, err)
	}
	const id = "mi-shop-910000000000009"
	var approved, models int
	err = tx.QueryRow(ctx, `select count(*) filter(where review_status='approved'),count(*) filter(where item_kind='auto_model') from catalog.collection_items where batch_id=$1`, id).Scan(&approved, &models)
	if err != nil || approved != 0 || models != 1 {
		t.Fatalf("approved %d models %d %v", approved, models, err)
	}
	if err = SetModel(ctx, tx, item.GoodsID, "wrong", "", "xiaomi.switch.w2"); err != ErrConflict {
		t.Fatal(err)
	}
	if err = SetModel(ctx, tx, item.GoodsID, "isa.magnet.dw2hl", "", "not.local.invalid"); err != ErrDecision {
		t.Fatal(err)
	}
	if err = SetModel(ctx, tx, item.GoodsID, "isa.magnet.dw2hl", "", "xiaomi.magnet.03"); err != nil {
		t.Fatal(err)
	}
	if err = Unlink(ctx, tx, item.GoodsID, "xiaomi.magnet.03", ""); err != nil {
		t.Fatal(err)
	}
	if err = SetModel(ctx, tx, item.GoodsID, "", "", "isa.magnet.dw2hl"); err != nil {
		t.Fatal(err)
	}
	for i, price := range []int64{12000, 13000, 5000, 5000} {
		item.Captured = item.Captured.Add(time.Minute)
		item.Price = &price
		r, e := SyncCollection(ctx, tx, dir, []mishop.Item{item})
		if e != nil || i < 2 && r.PendingAnomaly != 1 || i == 2 && r.PriceUpdated != 1 || i == 3 && r.Unchanged != 1 {
			t.Fatalf("price step %d %+v %v", i, r, e)
		}
	}
	original := items[0]
	review := ShopReview{GoodsID: original.GoodsID, Digest: original.Digest, Note: "checked", Binding: Binding{Brand: "小米", Name: original.Name, URL: original.URL, Confirmed: true}}
	if err = AdmitShop(ctx, tx, review, original); err != nil {
		t.Fatal(err)
	}
	if err = AdmitShop(ctx, tx, review, original); err != ErrConflict {
		t.Fatalf("duplicate approval: %v", err)
	}
}
