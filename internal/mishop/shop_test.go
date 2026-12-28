package mishop

import (
	"strings"
	"testing"
	"time"
)

func TestSearch(t *testing.T) {
	raw := `__jp0({"code":200,"data":{"pc_list":[{"product_id":"1","commodity_list":[{"name":"无关商品"}]},{"product_id":"2","commodity_list":[{"name":"智能开关","product_id":999}]},{"product_id":"3","commodity_list":[{"name":"智能开关 Pro"}]}]}});`
	ids, err := Search([]byte(raw), "开关", 1)
	if err != nil || len(ids) != 1 || ids[0] != 2 {
		t.Fatalf("%v %v", ids, err)
	}
	for _, bad := range []string{raw + "extra", strings.Replace(raw, "200", "401", 1), `__jp0({"code":200,"data":{}});`} {
		if _, err := Search([]byte(bad), "开关", 3); err == nil {
			t.Fatalf("accepted %s", bad)
		}
	}
}

func TestStoreVariants(t *testing.T) {
	raw := `{"code":200,"data":{"product_info":{"name":"开关 Mesh","product_desc":"<font>支持</font> 单零火","product_id":1},"goods_list":[
 {"goods_info":{"product_id":2,"goods_id":11,"name":"开关 单开","price":"84.9","market_price":99,"is_stock":false,"img_url":"//cdn.cnbj1.fds.api.mi-img.com/test.png"},"service_list":[{"price":"40"}]},
 {"goods_info":{"product_id":2,"goods_id":12,"name":"开关 双开","price":"0","market_price":null}},
 {"goods_info":{"product_id":2,"goods_id":13,"name":"开关 三开","price":"","img_url":"https://invalid.example/image"}}]}}`
	items, err := Parse([]byte(raw), 1, "开关", time.Now())
	if err != nil || len(items) != 3 {
		t.Fatal(err, items)
	}
	a := items[0]
	if a.Description != "支持 单零火" || *a.Price != 8490 || *a.MarketPrice != 9900 || *a.Stock || a.Category != "switch" || a.ProtocolHints[0] != "Mesh" || !strings.HasSuffix(a.URL, "product_id=1&default_goodsId=11") || a.Image == "" {
		t.Fatal(a)
	}
	if *items[1].Price != 0 || items[2].Price != nil || items[2].Image != "" {
		t.Fatal(items)
	}
	for _, bad := range []string{"-1", "12.555", "1e3", "面议"} {
		if _, err := Parse([]byte(strings.Replace(raw, "84.9", bad, 1)), 1, "", time.Now()); err == nil {
			t.Fatal(bad)
		}
	}
	if _, err := Parse([]byte(raw), 2, "", time.Now()); err == nil {
		t.Fatal("wrong product accepted")
	}
}

func TestProtocolEvidence(t *testing.T) {
	for _, tc := range []struct{ text, kind string }{
		{"无线连接 低功耗蓝牙（Mesh）", "参数图"},
		{"设备需搭配蓝牙Mesh网关", "网关要求"},
		{"产品型号 XMQBKG04LM", "产品型号"},
		{"是否支持 Wi-Fi？不支持。", ""},
	} {
		got := Extract(tc.text, "https://example.org")
		if tc.kind == "" && len(got) != 0 || tc.kind != "" && (len(got) != 1 || got[0].Kind != tc.kind) {
			t.Fatal(tc, got)
		}
	}
	raw := `{"data":{"extend_info":{"desc_tabs_view":[{"name":"商品详情","tab_content":[{"plain_view":{"img":"https://cdn.cnbj1.fds.api.mi-img.com/a"}},{"plain_view":{"img":"https://example.org/b"}},{"plain_view":{"img":"https://cdn.cnbj1.fds.api.mi-img.com/c","title":"价格说明"}}]}]}}}`
	if imgs := DetailImages([]byte(raw)); len(imgs) != 1 || !strings.HasSuffix(imgs[0], "/a") {
		t.Fatal(imgs)
	}
}

func TestShopCategory(t *testing.T) {
	for name, want := range map[string]string{
		"小米门窗传感器 2": "magnet-sensor", "米家蓝牙温湿度计": "temperature-humidity-sensor",
		"小米智能门锁": "lock", "小米智能摄像机": "camera", "米家智能窗帘": "curtain",
		"米家空气净化器": "air-purifier", "米家加湿器": "humidifier",
		"米家扫拖机器人": "vacuum", "米家净水器": "water-purifier", "米家电饭煲": "cooker",
		"未知型号": "other",
	} {
		if got := category(name); got != want {
			t.Errorf("%s: got %q, want %q", name, got, want)
		}
	}
}
