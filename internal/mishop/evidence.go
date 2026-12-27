package mishop

import (
	"encoding/json"
	"regexp"
	"strings"
)

// Product families can have multiple variants. Never assert these OCR matches
// as verified SKU attributes or assume a gateway protocol is a direct connection.
type Evidence struct {
	Kind string `json:"kind"`
	Text string `json:"text"`
	URL  string `json:"url"`
}

func DetailImages(raw []byte) []string {
	var r struct {
		Data struct {
			Extend struct {
				Tabs []struct {
					Name    string
					Content []struct {
						View struct {
							Image string `json:"img"`
							Title string
						} `json:"plain_view"`
					} `json:"tab_content"`
				} `json:"desc_tabs_view"`
			} `json:"extend_info"`
		}
	}
	if json.Unmarshal(raw, &r) != nil {
		return nil
	}
	var urls []string
	for _, tab := range r.Data.Extend.Tabs {
		if tab.Name != "商品详情" {
			continue
		}
		for i := len(tab.Content) - 1; i >= 0 && len(urls) < 5; i-- {
			v := tab.Content[i].View
			if v.Title == "价格说明" || v.Title == "官方微信" {
				continue
			}
			u := imageURL(v.Image)
			if strings.HasPrefix(u, "https://cdn.cnbj1.fds.api.mi-img.com/") || strings.HasPrefix(u, "https://cdn.cnbj0.fds.api.mi-img.com/") {
				urls = append(urls, u)
			}
		}
	}
	return urls
}

var wireless = regexp.MustCompile(`(?i)低功耗蓝牙[（( ]*mesh[）)]?|蓝牙[ ]*mesh|蓝牙|bluetooth[ ]*mesh|bluetooth|wi[-‐‑ ]?fi|zigbee|matter|thread`)
var gateway = regexp.MustCompile(`(?:必须搭配|需搭配|需要搭配|需配合|须搭配)[^。！？]{0,22}网关`)
var modelCode = regexp.MustCompile(`(?:产品型号|设备型号|型号)[：: \t]*([A-Za-z0-9][A-Za-z0-9/_-]{4,24})`)

func Extract(text, source string) []Evidence {
	var out []Evidence
	excerpt := func(start, end int) string {
		left, right := []rune(text[:start]), []rune(text[end:])
		return strings.TrimSpace(string(left[max(0, len(left)-14):]) + text[start:end] + string(right[:min(42, len(right))]))
	}
	if strings.Contains(text, "无线连接") || strings.Contains(text, "连接方式") {
		if pos := wireless.FindStringIndex(text); pos != nil {
			out = append(out, Evidence{"参数图", excerpt(pos[0], pos[1]), source})
		}
	}
	if pos := gateway.FindStringIndex(text); pos != nil {
		out = append(out, Evidence{"网关要求", excerpt(pos[0], pos[1]), source})
	}
	if pos := modelCode.FindStringSubmatchIndex(text); pos != nil {
		out = append(out, Evidence{"产品型号", excerpt(pos[0], pos[1]), source})
	}
	return out
}
