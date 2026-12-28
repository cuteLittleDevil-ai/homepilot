// Package mishop reads the public product data used by Xiaomi's China store.
// Store identifiers never imply a MIoT model, retail model or compatibility.
package mishop

import (
	"encoding/json"
	"fmt"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"time"
)

const DefaultDir = ".collector/mi-shop"

type Snapshot struct {
	Captured time.Time `json:"capturedAt"`
	Items    []Item    `json:"items"`
}
type Item struct {
	Evidence      []Evidence `json:"evidence,omitempty"`
	ProductID     int64      `json:"productId"`
	GoodsID       int64      `json:"goodsId"`
	CommodityID   int64      `json:"commodityId"`
	SKU           int64      `json:"storeSku"`
	Name          string     `json:"name"`
	Family        string     `json:"family"`
	Description   string     `json:"description,omitempty"`
	Category      string     `json:"category"`
	Price         *int64     `json:"priceFen"`
	MarketPrice   *int64     `json:"marketPriceFen"`
	OnSale        *bool      `json:"onSale"`
	Stock         *bool      `json:"stock"`
	Image         string     `json:"imageUrl,omitempty"`
	ProtocolHints []string   `json:"protocolHints,omitempty"`
	URL           string     `json:"url"`
	Source        string     `json:"source"`
	Digest        string     `json:"sha256"`
	Captured      time.Time  `json:"capturedAt"`
}

func Search(raw []byte, keyword string, limit int) ([]int64, error) {
	// The store returns JSONP. Only decode the exact wrapper we requested.
	s, ok := strings.CutPrefix(strings.TrimSpace(string(raw)), "__jp0(")
	if !ok || !strings.HasSuffix(s, ");") {
		return nil, fmt.Errorf("unexpected search response")
	}
	var response struct {
		Code int
		Data struct {
			Products []struct {
				ID       string                  `json:"product_id"`
				Variants []struct{ Name string } `json:"commodity_list"`
			} `json:"pc_list"`
		}
	}
	if err := json.Unmarshal([]byte(strings.TrimSuffix(s, ");")), &response); err != nil || response.Code != 200 {
		return nil, fmt.Errorf("invalid store search response (code %d)", response.Code)
	}
	var ids []int64
	seen := map[int64]bool{}
	for _, p := range response.Data.Products {
		for _, v := range p.Variants {
			if !contains(v.Name, keyword) {
				continue
			}
			id, err := strconv.ParseInt(p.ID, 10, 64)
			if err != nil || id <= 0 {
				return nil, fmt.Errorf("invalid search product ID")
			}
			if !seen[id] {
				ids = append(ids, id)
				seen[id] = true
			}
			if len(ids) == limit {
				return ids, nil
			}
			break
		}
	}
	if len(ids) == 0 {
		return nil, fmt.Errorf("no matching product for %q", keyword)
	}
	return ids, nil
}

func contains(name, keyword string) bool {
	normalize := func(s string) string { return strings.ToLower(strings.Join(strings.Fields(s), "")) }
	return strings.Contains(normalize(name), normalize(keyword))
}

var amount = regexp.MustCompile(`^[0-9]{1,13}(\.[0-9]{1,2})?$`)

func fen(raw json.RawMessage) (*int64, error) {
	if len(raw) == 0 || string(raw) == "null" || string(raw) == `""` {
		return nil, nil
	}
	var n json.Number
	if json.Unmarshal(raw, &n) != nil || !amount.MatchString(n.String()) {
		return nil, fmt.Errorf("invalid CNY amount")
	}
	whole, part, _ := strings.Cut(n.String(), ".")
	price, err := strconv.ParseInt(whole+(part + "00")[:2], 10, 64)
	return &price, err
}

func category(name string) string {
	for _, pair := range [][2]string{
		{"人在传感器", "occupancy-sensor"}, {"人体存在", "occupancy-sensor"}, {"人体传感器", "motion-sensor"}, {"网关", "gateway"}, {"开关", "switch"}, {"吸顶灯", "light"}, {"台灯", "light"}, {"灯泡", "light"}, {"夜灯", "night-light"}, {"插座", "outlet"},
		{"门窗传感器", "magnet-sensor"}, {"温湿度计", "temperature-humidity-sensor"},
		{"智能门锁", "lock"}, {"摄像机", "camera"}, {"智能窗帘", "curtain"},
		{"空气净化器", "air-purifier"}, {"加湿器", "humidifier"},
		{"扫拖机器人", "vacuum"}, {"净水器", "water-purifier"}, {"电饭煲", "cooker"},
		{"空调", "air-conditioner"}, {"冰箱", "fridge"}, {"洗衣机", "washer"},
	} {
		if strings.Contains(name, pair[0]) {
			return pair[1]
		}
	}
	return "other"
}

var protocol = regexp.MustCompile(`(?i)蓝牙[ ]*mesh|蓝牙|bluetooth[ ]*mesh|bluetooth|wi-?fi|zigbee|matter|thread|mesh`)

func hints(name string) []string {
	seen := map[string]bool{}
	var list []string
	for _, match := range protocol.FindAllString(name, -1) {
		key := strings.ToLower(match)
		if !seen[key] {
			list = append(list, match)
			seen[key] = true
		}
	}
	return list
}

func imageURL(s string) string {
	if strings.HasPrefix(s, "//") {
		s = "https:" + s
	}
	u, err := url.Parse(s)
	if err != nil || u.Scheme != "https" || u.User != nil || (!strings.HasSuffix(u.Hostname(), ".mi-img.com") && !strings.HasSuffix(u.Hostname(), ".mifile.cn")) {
		return ""
	}
	return u.String()
}

func BuyURL(id int64) string {
	return fmt.Sprintf("https://www.mi.com/shop/buy/detail?product_id=%d", id)
}
func SourceURL(id int64) string {
	return fmt.Sprintf("https://api2.order.mi.com/product/view?product_id=%d&version=2", id)
}

type productResponse struct {
	Code int
	Data struct {
		Product struct {
			ID          int64 `json:"product_id"`
			Name        string
			Description string `json:"product_desc"`
			Enabled     *bool  `json:"is_enable"`
		} `json:"product_info"`
		Goods []struct {
			Info struct {
				ID          int64 `json:"product_id"`
				GoodsID     int64 `json:"goods_id"`
				CommodityID int64 `json:"commodity_id"`
				SKU         int64
				Name        string
				Price       json.RawMessage
				Market      json.RawMessage `json:"market_price"`
				OnSale      *bool           `json:"is_sale"`
				Stock       *bool           `json:"is_stock"`
				Image       string          `json:"img_url"`
				Images      []string        `json:"imgs"`
			} `json:"goods_info"`
		} `json:"goods_list"`
	}
}

func Parse(raw []byte, id int64, keyword string, at time.Time) ([]Item, error) {
	var r productResponse
	if err := json.Unmarshal(raw, &r); err != nil {
		return nil, fmt.Errorf("invalid store detail: %w", err)
	}
	p := r.Data.Product
	if r.Code != 200 || id <= 0 || p.ID != id || strings.TrimSpace(p.Name) == "" || len(r.Data.Goods) == 0 || (p.Enabled != nil && !*p.Enabled) {
		return nil, fmt.Errorf("missing, disabled or mismatched product %d (code %d)", id, r.Code)
	}
	digest := Digest(raw)
	var items []Item
	for _, g := range r.Data.Goods {
		v := g.Info
		if v.GoodsID <= 0 || v.ID <= 0 || strings.TrimSpace(v.Name) == "" {
			return nil, fmt.Errorf("invalid variant for product %d", id)
		}
		if !contains(v.Name, keyword) && !contains(p.Name, keyword) {
			continue
		}
		price, err := fen(v.Price)
		if err != nil {
			return nil, fmt.Errorf("goods %d price: %w", v.GoodsID, err)
		}
		market, err := fen(v.Market)
		if err != nil {
			return nil, fmt.Errorf("goods %d market_price: %w", v.GoodsID, err)
		}
		img := imageURL(v.Image)
		if img == "" && len(v.Images) > 0 {
			img = imageURL(v.Images[0])
		}
		items = append(items, Item{ProductID: v.ID, GoodsID: v.GoodsID, CommodityID: v.CommodityID, SKU: v.SKU, Name: v.Name, Family: p.Name, Description: description(p.Description), Category: category(v.Name), Price: price, MarketPrice: market, OnSale: v.OnSale, Stock: v.Stock, Image: img, ProtocolHints: hints(p.Name + " " + v.Name), URL: BuyURL(id) + "&default_goodsId=" + strconv.FormatInt(v.GoodsID, 10), Source: SourceURL(id), Digest: digest, Captured: at})
	}
	if len(items) == 0 {
		return nil, fmt.Errorf("product %d does not match search", id)
	}
	return items, nil
}
