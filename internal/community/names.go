package community

import (
	"encoding/json"
	"os"
	"regexp"
	"slices"
	"strings"
)

type ProductName struct{ Name, Description string }
type Names map[string]ProductName

const NamesPath = ".collector/community/miot-names.json"

func LoadNames(path string) (Names, error) {
	raw, err := os.ReadFile(path)
	if os.IsNotExist(err) {
		return Names{}, nil
	}
	if err != nil {
		return nil, err
	}
	var names Names
	err = json.Unmarshal(raw, &names)
	return names, err
}

var punctuation = strings.NewReplacer(" ", "", "（", "", "）", "", "(", "", ")", "", "　", "", "米家智能吸顶灯", "米家吸顶灯")
var switchYear = regexp.MustCompile(`([单双三四]开)(20[0-9]{2}版)$`)
var doorStyle = regexp.MustCompile(`([0-9]+l)(三门|十字|法式|对开)$`)
var colorNames = []struct{ word, group string }{
	{"深空灰", "灰"}, {"灰色", "灰"}, {"深色版", "灰"}, {"霜雪白", "白"}, {"冰晶白", "白"}, {"白色", "白"}, {"黑色", "黑"}, {"星缎银", "银"},
}

func productKey(name string) (string, string) {
	key := strings.ToLower(punctuation.Replace(name))
	color := ""
	for _, c := range colorNames {
		if strings.Contains(key, c.word) {
			key = strings.ReplaceAll(key, c.word, "")
			color = c.group
			break
		}
	}
	if strings.Contains(key, "开关") {
		key = switchYear.ReplaceAllString(key, "${2}${1}")
	}
	if strings.Contains(key, "冰箱") {
		key = doorStyle.ReplaceAllString(key, "${2}${1}")
	}
	return key, color
}

// Compare full product names. Do not drop generation, Pro, capacity or gang count.
func (n Names) Models(name string) []string {
	key, color := productKey(name)
	if key == "" {
		return nil
	}
	var exact, unspecified []string
	for model, p := range n {
		k, c := productKey(p.Name)
		if k != key {
			continue
		}
		if c == "" {
			_, c = productKey(p.Description)
		}
		switch {
		case color == "":
			unspecified = append(unspecified, model)
		case color == c:
			exact = append(exact, model)
		case c == "":
			unspecified = append(unspecified, model)
		}
	}
	if len(exact) == 0 {
		exact = unspecified
	}
	slices.Sort(exact)
	return exact
}
