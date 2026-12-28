package community

import (
	"regexp"
	"strconv"
	"strings"

	"github.com/cuteLittleDevil-ai/homepilot/internal/mishop"
)

type Hint struct {
	Code     string  `json:"code"`
	Position int     `json:"position,omitempty"`
	URL      string  `json:"url,omitempty"`
	Matches  []Entry `json:"matches,omitempty"`
	Similar  bool    `json:"similar,omitempty"`
}

var retailToken = regexp.MustCompile(`\b[A-Za-z]{2}[A-Za-z0-9/-]{2,22}[A-Za-z0-9]\b`)
var noise = regexp.MustCompile(`^(IOS[0-9]|CLASS[0-9]|FAT[0-9]|MINI[0-9]|WCK-|DZFDS-|CR[0-9]{4}$|GB[/0-9]|CQC|WTS|RCVC|CEL-|KJ[0-9]|JKK[0-9]|[A-Z]+[0-9]{7,}|.*-(JZ|RD)$)`)
var modelLabel = regexp.MustCompile(`(产品|设备|规格|新旧|新|旧)型号`)

// Suggestions preserve the OCR spelling. Only a single ambiguous glyph may
// differ from a known retail code, never from an entered SKU.
func (idx *Index) Suggestions(sku string, pages []mishop.PageText) []Hint {
	var hints []Hint
	seen := map[string]bool{}
	if sku = strings.TrimSpace(sku); sku != "" {
		hints = append(hints, Hint{Code: sku, Matches: idx.BySKU(sku)})
	}
	for _, page := range pages {
		if page.Position <= 0 || !modelLabel.MatchString(page.Text) {
			continue
		}
		for _, token := range retailToken.FindAllString(page.Text, -1) {
			code := strings.ToUpper(token)
			if seen[code] || noise.MatchString(code) || !strings.ContainsAny(code, "0123456789") {
				continue
			}
			seen[code] = true
			h := Hint{Code: token, Position: page.Position, URL: page.URL, Matches: idx.BySKU(code)}
			if len(h.Matches) == 0 && len(code) >= 7 {
				for i, c := range code {
					if j := strings.IndexRune("O0S5", c); j >= 0 {
						alternate := code[:i] + string("0O5S"[j]) + code[i+1:]
						h.Matches = append(h.Matches, idx.BySKU(alternate)...)
					}
				}
				h.Similar = len(h.Matches) > 0
			}
			hints = append(hints, h)
		}
	}
	return hints
}

var gang = regexp.MustCompile(`([单双三四一二1234])开`)
var communityGang = regexp.MustCompile(`(?i)\b([1-4])[- ]*(?:gang|keys?)\b`)

func gangCount(name string) string {
	m := gang.FindStringSubmatch(name)
	if m == nil {
		return ""
	}
	switch m[1] {
	case "单", "一":
		return "1"
	case "双", "二":
		return "2"
	case "三":
		return "3"
	case "四":
		return "4"
	}
	return m[1]
}

func (idx *Index) Conflict(name, model string, channels int) string {
	n := gangCount(name)
	if n == "" || !strings.Contains(name, "开关") {
		return ""
	}
	if channels > 0 && strings.HasPrefix(model, "xiaomi.switch.") && n != strconv.Itoa(channels) {
		return "商城 " + n + " 开，MIoT 声明 " + strconv.Itoa(channels) + " 路开关"
	}
	for _, e := range idx.ByModel(model) {
		if m := communityGang.FindStringSubmatch(e.Name); m != nil && m[1] != n {
			return "商城 " + n + " 开，社区 " + m[1] + " 开"
		}
	}
	return ""
}
