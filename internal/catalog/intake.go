package catalog

import (
	"context"
	"encoding/json"
	"strconv"
	"strings"

	"github.com/cuteLittleDevil-ai/homepilot/internal/mishop"
)

// Collection admits a catalog row, never a human approval or a release.
func collectProduct(ctx context.Context, db modelDB, dir string, item mishop.Item) (bool, error) {
	if item.GoodsID <= 0 || item.Captured.IsZero() || strings.TrimSpace(item.Name) == "" || !validSource(item.URL) {
		return false, ErrDecision
	}
	raw, err := mishop.RawDetail(dir, item.Digest)
	if err != nil {
		return false, err
	}
	var source struct {
		Data struct {
			Product struct {
				ID int64 `json:"product_id"`
			} `json:"product_info"`
		}
	}
	if json.Unmarshal(raw, &source) != nil {
		return false, ErrDecision
	}
	products, err := mishop.Parse(raw, source.Data.Product.ID, "", item.Captured)
	if err != nil {
		return false, err
	}
	for _, p := range products {
		if p.GoodsID != item.GoodsID {
			continue
		}
		if p.Name != item.Name || p.URL != item.URL || !sameInt64Ptr(p.Price, item.Price) {
			return false, ErrConflict
		}
		brand := ""
		for _, v := range []string{"小米", "米家"} {
			if strings.Contains(p.Name, v) {
				brand = v
				break
			}
		}
		b := Binding{Name: p.Name, Brand: brand, URL: p.URL, PriceFen: p.Price}
		if p.Price != nil {
			b.PriceURL = p.URL
		}
		p.Evidence = item.Evidence
		data, err := json.Marshal(struct {
			Binding
			Quote mishop.Item
		}{b, p})
		if err != nil {
			return false, err
		}
		tag, err := db.Exec(ctx, `insert into catalog.collection_items(batch_id,item_key,item_kind,payload,source_url,captured_at,review_note,content_hash)
   values($1,'product','shop_product',$2,$3,$4,'商城自动入库，尚未核实发布资料',$5) on conflict do nothing`, "mi-shop-"+strconv.FormatInt(p.GoodsID, 10), data, p.URL, p.Captured, hash(data))
		return tag.RowsAffected() == 1, err
	}
	return false, ErrConflict
}
