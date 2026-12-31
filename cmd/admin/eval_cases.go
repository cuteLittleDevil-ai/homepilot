package main

import (
	"context"
	"fmt"
	"slices"
	"strings"
)

// These are independently labelled predicates, never parsed by the recommender.
// Bump the revision when a query, expected constraint or scoring rule changes.
const evalRevision = "catalog-1"

type evalQuestion struct {
	Scene                   *sceneSpec `json:"-"`
	Query, Kind             string
	Name, Model, Capability string
	MaxFen                  int64
}

var evalSets = map[string][]evalQuestion{
	"scene": sceneQuestions(),
	"dev": {
		{Query: "查找 XMQBKG05LM", Kind: "型号", Model: "XMQBKG05LM"},
		{Query: "怎么检测房间里有没有人？", Kind: "能力", Capability: "occupancy-status"},
		{Query: "150 元以内，哪些开关支持双击？", Kind: "预算", Name: "开关", Capability: "double-click", MaxFen: 15000},
		{Query: "需要能设置目标湿度的加湿器", Kind: "能力", Name: "加湿器", Capability: "target-humidity"},
		{Query: "哪款插座能看耗电量？", Kind: "能力", Name: "插座", Capability: "power-consumption"},
		{Query: "199 元以内能调光的台灯", Kind: "预算", Name: "台灯", Capability: "brightness", MaxFen: 19900},
		{Query: "找一台 xiaomi.light.thin02", Kind: "型号", Model: "xiaomi.light.thin02"},
		{Query: "1 元以内的开关", Kind: "边界", Name: "开关", MaxFen: 100},
	},
	"test": {
		{Query: "想看 XMPIRO25XS 的资料", Kind: "型号", Model: "XMPIRO25XS"},
		{Query: "请找 xiaomi.switch.2pro22 这款商品", Kind: "型号", Model: "xiaomi.switch.2pro22"},
		{Query: "米家 xiaomi.humidifier.4lite 是哪一款？", Kind: "型号", Model: "xiaomi.humidifier.4lite"},
		{Query: "XMQBKG06LM 支持长按吗？", Kind: "型号", Model: "XMQBKG06LM", Capability: "long-press"},
		{Query: "有人经过时能检测到的传感器", Kind: "能力", Name: "传感器", Capability: "motion-detected"},
		{Query: "哪款温湿度计能读取相对湿度？", Kind: "能力", Name: "温湿度计", Capability: "relative-humidity"},
		{Query: "有哪些能调色温的吸顶灯？", Kind: "能力", Name: "吸顶灯", Capability: "color-temperature"},
		{Query: "哪些开关能看实时功率？", Kind: "能力", Name: "开关", Capability: "electric-power"},
		{Query: "能检测光照强度的传感器有哪些？", Kind: "能力", Name: "传感器", Capability: "illumination"},
		{Query: "想要一台能设置目标温度的冰箱", Kind: "能力", Name: "冰箱", Capability: "target-temperature"},
		{Query: "预算 320 元能调目标湿度的加湿器", Kind: "预算", Name: "加湿器", Capability: "target-humidity", MaxFen: 32000},
		{Query: "低于 80 元，哪些开关能长按？", Kind: "预算", Name: "开关", Capability: "long-press", MaxFen: 7999},
		{Query: "600 元以内支持调光的吸顶灯", Kind: "预算", Name: "吸顶灯", Capability: "brightness", MaxFen: 60000},
		{Query: "想买能统计用电量的开关，最多 129 元", Kind: "预算", Name: "开关", Capability: "power-consumption", MaxFen: 12900},
		{Query: "低于 199 元能调亮度的台灯", Kind: "边界", Name: "台灯", Capability: "brightness", MaxFen: 19899},
		{Query: "预算 50 元，哪款传感器能检测人体存在？", Kind: "边界", Name: "传感器", Capability: "occupancy-status", MaxFen: 5000},
	},
}

type evalProduct struct {
	ID, Name, Model, SKU string
	Price                *int64
	Codes                []string
}

func (q evalQuestion) matches(p evalProduct) bool {
	if q.Scene != nil {
		return slices.ContainsFunc(q.Scene.Roles, func(role sceneRole) bool { return role.matches(p) })
	}
	return strings.Contains(p.Name, q.Name) &&
		(q.Model == "" || strings.EqualFold(q.Model, p.Model) || strings.EqualFold(q.Model, p.SKU)) &&
		(q.MaxFen == 0 || p.Price != nil && *p.Price <= q.MaxFen) &&
		(q.Capability == "" || slices.Contains(p.Codes, q.Capability))
}

func (s server) evalProducts(ctx context.Context, version int64) ([]evalProduct, error) {
	rows, err := s.db.Query(ctx, `select d.variant_id,d.display_name,d.model_id,coalesce(d.retail_model,''),p.amount_fen,
 array(select distinct c.member_code from catalog.device_identifiers i
 join catalog.device_capabilities c using(release_id,spec_urn)
 where i.release_id=d.release_id and i.variant_id=d.variant_id and i.namespace='miot')
 from catalog.devices d join catalog.catalog_versions v using(release_id)
 left join catalog.device_prices p on p.release_id=d.release_id and p.variant_id=d.variant_id and p.is_reference
 where d.release_id=$1 and v.graph_status='ready' order by d.variant_id`, version)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var products []evalProduct
	for rows.Next() {
		var p evalProduct
		if err := rows.Scan(&p.ID, &p.Name, &p.Model, &p.SKU, &p.Price, &p.Codes); err != nil {
			return nil, err
		}
		products = append(products, p)
	}
	if len(products) == 0 {
		return nil, fmt.Errorf("empty release")
	}
	return products, rows.Err()
}
