package catalog

import (
	"encoding/json"
	"errors"
	"os"
	"slices"
	"strings"
	"testing"

	"github.com/cuteLittleDevil-ai/homepilot/internal/miot"
)

func TestIsolatedCorrectDuplicateSKU(t *testing.T) {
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
	_, err = tx.Exec(ctx, `insert into catalog.collection_items
	 (batch_id,item_key,item_kind,payload,source_url,captured_at,review_status,content_hash)
	 select 'mi-shop-'||id,'product','shop_product',jsonb_build_object('Confirmed',true,'Brand','test',
	 'Name','test-'||id,'SKU',sku,'URL','https://example.org','Quote',jsonb_build_object('goodsId',id)),
	 'https://example.org',now(),'approved','fixture'
	 from (values(991001,'test-A'),(991002,'test-a'),(991003,'test-B')) as items(id,sku)`)
	if err != nil {
		t.Fatal(err)
	}
	p, err := Plan(ctx, tx)
	want := PublishConflict{"sku", "test-A", "mi-shop-991001", "test-991001"}
	if err != nil || !p.Conflict || !slices.Contains(p.Conflicts, want) {
		t.Fatalf("missing duplicate: %v %v", p.Conflicts, err)
	}
	d := ProductCorrection{GoodsID: 991001, Batch: want.Batch, Previous: want.Value, Note: "checked", SKU: "test-A"}
	if err := CorrectProduct(ctx, tx, d); !errors.Is(err, ErrDecision) {
		t.Fatalf("unchanged SKU: %v", err)
	}
	d.SKU = "test-B"
	if err := CorrectProduct(ctx, tx, d); !errors.Is(err, ErrConflict) {
		t.Fatalf("new conflict: %v", err)
	}
	d.SKU = "test-C"
	if err := CorrectProduct(ctx, tx, d); err != nil {
		t.Fatal(err)
	}
	if err := CorrectProduct(ctx, tx, d); !errors.Is(err, ErrConflict) {
		t.Fatalf("stale correction: %v", err)
	}
}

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

func TestIsolatedStandaloneShopProductIsPublishable(t *testing.T) {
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
 values('mi-shop-999991','product','shop_product','{"Confirmed":true,"Brand":"小米","Name":"测试独立商品1","SKU":"","PriceFen":12900,"Quote":{"productId":25749,"goodsId":999991,"category":"switch"}}'::jsonb,'https://www.mi.com/shop/buy/detail?product_id=25749',now(),'approved','h1'),
 ('mi-shop-999992','product','shop_product','{"Confirmed":true,"Brand":"小米","Name":"测试独立商品2","SKU":"","PriceFen":14900,"Quote":{"productId":25749,"goodsId":999992,"category":"switch"}}'::jsonb,'https://www.mi.com/shop/buy/detail?product_id=25749',now(),'approved','h2')`)
	if err != nil {
		t.Fatal(err)
	}
	after, err := Plan(ctx, tx)
	if err != nil {
		t.Fatal(err)
	}
	if after.Devices != before.Devices+2 || after.shopDevices != before.shopDevices+2 || after.Capabilities != before.Capabilities || after.Conflict != before.Conflict || !after.Changed {
		t.Fatalf("unexpected standalone shop preview: %+v (before %+v)", after, before)
	}
}

func TestIsolatedPublishModelAssociations(t *testing.T) {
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
	preview := func() Preview {
		t.Helper()
		p, err := Plan(ctx, tx)
		if err != nil {
			t.Fatal(err)
		}
		return p
	}
	before := preview()
	insert := func(batch, key, kind, status, url string, value any) {
		t.Helper()
		raw, err := json.Marshal(value)
		if err != nil {
			t.Fatal(err)
		}
		_, err = tx.Exec(ctx, `insert into catalog.collection_items
 (batch_id,item_key,item_kind,review_status,source_url,captured_at,payload,content_hash)
 values($1,$2,$3,$4,$5,now(),$6,$7)`, batch, key, kind, status, url, raw, hash(raw))
		if err != nil {
			t.Fatal(err)
		}
	}
	const batch = "miot-association-test"
	d := miot.Device{Type: "urn:miot-spec-v2:device:switch:99101", Model: "test.switch.publish", Status: "released", Version: 1, Timestamp: 1}
	insert(batch, d.Type, "device", "pending", origin+"instances?status=all", d)
	edge := miot.Edge{Kind: "DECLARES", SIID: 2, Service: "urn:miot-spec-v2:service:switch:1", MemberKind: "property", Member: miot.Member{IID: 1, Type: "urn:miot-spec-v2:property:on:1", Format: "bool", Access: []string{"read"}}}
	insert(batch, d.Type+"/2/property/1", "capability", "pending", origin+"instance?type="+d.Type, edge)
	edge.IID, edge.Access = 2, nil
	insert(batch, d.Type+"/2/property/2", "capability", "pending", origin+"instance?type="+d.Type, edge)
	for _, name := range []string{"auto", "manual", "pending", "revoked"} {
		shop := "mi-shop-test-" + name
		product, link := "approved", "pending"
		if name == "pending" {
			product = "pending"
		}
		if name == "revoked" {
			link = "revoked"
		}
		insert(shop, "product", "shop_product", product, "https://example.org", map[string]any{"Confirmed": true, "Brand": "test", "Name": name, "SKU": shop})
		insert(shop, "auto-model", "auto_model", link, "https://example.org", map[string]any{"model": d.Model, "manual": name == "manual"})
	}
	after := preview()
	if after.Devices != before.Devices+3 || after.associations != before.associations+2 || after.Capabilities != before.Capabilities+1 || after.Conflict != before.Conflict || !after.Changed {
		t.Fatalf("unexpected deltas: devices %d, associations %d, capabilities %d", after.Devices-before.Devices, after.associations-before.associations, after.Capabilities-before.Capabilities)
	}
	var shops []string
	if err := tx.QueryRow(ctx, eligible+`select array_agg(batch_id order by batch_id) from associations where spec_batch=$2`, after.technical, batch).Scan(&shops); err != nil || !slices.Equal(shops, []string{"mi-shop-test-auto", "mi-shop-test-manual"}) {
		t.Fatalf("unexpected associations %v: %v", shops, err)
	}
	if _, err := tx.Exec(ctx, `update catalog.collection_items set review_status='rejected' where batch_id=$1 and item_kind='device'`, batch); err != nil {
		t.Fatal(err)
	}
	rejected := preview()
	if rejected.associations != before.associations || rejected.Capabilities != before.Capabilities || rejected.Token == after.Token {
		t.Fatal("rejected specification remained eligible or preview did not expire")
	}
}
