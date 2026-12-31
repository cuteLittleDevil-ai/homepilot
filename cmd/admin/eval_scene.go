package main

import (
	"slices"
	"strings"
)

// Expectations are authored independently of planRetrieval. A capability
// declaration identifies candidates, never a verified automation or pairing.
type sceneRole struct {
	Category    string   `json:"category"`
	Code        string   `json:"code"`
	IDs         []string `json:"ids,omitempty"`
	Sources     []string `json:"sources,omitempty"`
	Recommended bool     `json:"recommended,omitempty"`
}
type sceneSpec struct {
	Expected  []string    `json:"expected"`
	Required  string      `json:"required"`
	Forbidden string      `json:"forbidden"`
	Roles     []sceneRole `json:"roles"`
	RouteOK   *bool       `json:"routeOK,omitempty"`
	LightUsed bool        `json:"lightUsed,omitempty"`
}

func sceneQuestions() []evalQuestion {
	joint := []string{"Vector + Hybrid", "KG-RAG", "LightRAG"}
	motion := sceneRole{Category: "传感器", Code: "motion-detected"}
	presence := sceneRole{Category: "传感器", Code: "occupancy-status"}
	lux := sceneRole{Category: "传感器", Code: "illumination"}
	lamp := sceneRole{Category: "吸顶灯", Code: "on"}
	dim := sceneRole{Category: "台灯", Code: "brightness"}
	socket := sceneRole{Category: "插座", Code: "on"}
	humidity := sceneRole{Category: "温湿度计", Code: "relative-humidity"}
	humidifier := sceneRole{Category: "加湿器", Code: "target-humidity"}
	button := sceneRole{Category: "开关", Code: "double-click"}
	door := sceneRole{Category: "门窗传感器", Code: "contact-state"}
	curtain := sceneRole{Category: "窗帘", Code: "motor-control"}
	var questions []evalQuestion
	add := func(kind, query string, expected []string, required, forbidden string, roles ...sceneRole) {
		questions = append(questions, evalQuestion{Query: query, Kind: kind, Scene: &sceneSpec{Expected: expected, Required: required, Forbidden: forbidden, Roles: roles}})
	}
	add("照明联动", "走廊有人经过时自动打开吸顶灯，传感器和灯怎么搭配？", joint, "移动事件可作触发条件，吸顶灯可执行开灯，平台支持这两个型号的规则。", "不能仅凭两款设备都可联网就承诺联动。", motion, lamp)
	add("多条件", "老人夜里起床时自动开吸顶灯，白天不要开，怎么实现？", joint, "移动触发、照度阈值或时段条件、灯具动作及组合规则。", "检测到移动不代表能区分昼夜。", motion, lux, lamp)
	add("静态在场", "坐着看书很久不动，怎样让台灯一直亮着，离开才调暗？", joint, "静态在场、离开判定、台灯调光和触发延时。", "不能把一段时间没有移动当作人已离开。", presence, dim)
	add("跨品类", "温湿度计和加湿器怎样联动，把卧室湿度稳定在 50% 左右？", joint, "外部湿度读数可触发控制，加湿器可设目标，需核对阈值及控制规则。", "不能保证恒定湿度，也不能假设加湿器读取外部传感器。", humidity, humidifier)
	add("兼容性", "双击墙壁开关能直接联动另一盏吸顶灯吗？需要网关吗？", joint, "指定按键的双击事件、灯具控制动作、网关和平台配置要求。", "不能从双击声明推断无需网关。", button, lamp)
	add("离线条件", "门窗传感器和插座联动，开窗就断电，断网还能执行吗？", joint, "开窗状态、插座开断、规则执行位置及断网运行条件。", "不能把支持远程控制等同于支持离线自动化。", door, socket)
	add("组合控制", "离家后自动关闭吸顶灯和插座，怎么判断屋里已经没人？", joint, "检测范围、无人持续时间和两个设备各自的关闭动作。", "单个房间无人不能证明全屋无人。", presence, lamp, socket)
	add("条件触发", "阳光太强时窗帘自己合上，需要买什么？", joint, "照度可作阈值条件，窗帘支持关闭动作，平台能关联两端。", "不能从照度读数推断存在可用的自动控制规则。", lux, curtain)
	add("设备替代", "人体传感器和人在传感器的功能相似吗？静坐时能互相替代吗？", joint, "分别核对移动与在场声明、静止检测条件和两款设备的覆盖范围。", "不能将移动事件等同于持续存在检测。", motion, presence)
	add("跨设备", "门锁解锁后自动开吸顶灯，如何只在光线暗时执行？", joint, "解锁事件、照度条件与开灯动作均能用于同一条规则。", "开门状态不能替代特定解锁事件。", sceneRole{Category: "门锁", Code: "lock-event"}, lux, lamp)
	add("单品对照", "只想看插座累计用电量，有哪些选择？", []string{"KG-RAG"}, "核对插座累计电量属性、单位及统计周期。", "不能用实时功率代替累计电量。", sceneRole{Category: "插座", Code: "power-consumption"})
	add("口语对照", "书桌上的灯太刺眼了，想换一盏能调暗的台灯。", []string{"Vector + Hybrid"}, "核对台灯亮度是否可调及最低亮度。", "不能从调光声明推断无频闪或护眼效果。", dim)
	return questions
}

func (role sceneRole) matches(p evalProduct) bool {
	return strings.Contains(p.Name, role.Category) && slices.Contains(p.Codes, role.Code)
}

func (s *sceneSpec) freeze(products []evalProduct) *sceneSpec {
	frozen := *s
	frozen.Roles = slices.Clone(s.Roles)
	for i, role := range frozen.Roles {
		for _, p := range products {
			if role.matches(p) {
				frozen.Roles[i].IDs = append(frozen.Roles[i].IDs, p.ID)
			}
		}
	}
	return &frozen
}

func (s *sceneSpec) score(t recommendationTrace, gold, final []string) {
	if t.Routing != nil {
		first := t.Routing.Routes
		if t.Routing.Fallback != "" {
			first = first[:len(first)-1]
		}
		ok := len(first) == len(s.Expected) && !slices.ContainsFunc(s.Expected, func(v string) bool { return !slices.Contains(first, v) })
		s.RouteOK = &ok
	}
	for i := range s.Roles {
		role := &s.Roles[i]
		acceptable := func(id string) bool { return slices.Contains(gold, id) && slices.Contains(role.IDs, id) }
		role.Recommended = slices.ContainsFunc(final, acceptable)
		for _, route := range t.Recall {
			if route.Skipped || route.Message != "" {
				continue
			}
			if route.Name == "LightRAG" {
				s.LightUsed = true
			}
			if slices.ContainsFunc(route.topIDs(6), acceptable) {
				role.Sources = append(role.Sources, route.Name)
			}
		}
	}
}
