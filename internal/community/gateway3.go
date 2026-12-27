// Package community parses read-only device mapping tables maintained by
// open-source communities (such as XiaomiGateway3) to assist human review.
// Matches are suggestions only and never auto-approve catalog bindings.
package community

import (
	"bufio"
	"fmt"
	"os"
	"regexp"
	"strings"
)

const (
	DefaultGateway3Path = ".collector/community/xiaomi-gateway3-devices.md"
	Gateway3SourceBase  = "https://github.com/AlexxIT/XiaomiGateway3/blob/master/DEVICES.md"
)

type Entry struct {
	Source    string   `json:"source"`
	Section   string   `json:"section"`
	Protocol  string   `json:"protocol,omitempty"`
	Brand     string   `json:"brand"`
	Name      string   `json:"name"`
	Region    string   `json:"region,omitempty"`
	SKUs      []string `json:"skus"`
	Models    []string `json:"models"`
	Entities  []string `json:"entities,omitempty"`
	SourceURL string   `json:"sourceUrl"`
}

type Index struct {
	Entries []Entry
	byModel map[string][]Entry
	bySKU   map[string][]Entry
}

var skuPattern = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9/_-]{2,}$`)

func LoadGateway3(path string) (*Index, error) {
	f, err := os.Open(path)
	if os.IsNotExist(err) {
		return NewIndex(nil), nil
	}
	if err != nil {
		return nil, err
	}
	defer f.Close()
	return ParseGateway3(f)
}

func ParseGateway3(r interface{ Read([]byte) (int, error) }) (*Index, error) {
	scanner := bufio.NewScanner(r)
	scanner.Buffer(make([]byte, 0, 64*1024), 1024*1024)
	var entries []Entry
	section := ""
	lineNo := 0
	for scanner.Scan() {
		lineNo++
		line := strings.TrimSpace(scanner.Text())
		if strings.HasPrefix(line, "## ") {
			section = strings.TrimSpace(strings.TrimPrefix(line, "## "))
			continue
		}
		if !strings.HasPrefix(line, "|") || strings.HasPrefix(line, "|Brand|") || strings.HasPrefix(line, "|---") {
			continue
		}
		cols := strings.Split(strings.Trim(line, "|"), "|")
		if len(cols) < 4 {
			continue
		}
		brand := strings.TrimSpace(cols[0])
		name := strings.TrimSpace(cols[1])
		rawModels := strings.TrimSpace(cols[2])
		rawEntities := strings.TrimSpace(cols[3])
		if brand == "" || rawModels == "" {
			continue
		}
		var skus, models []string
		for _, tok := range strings.Split(rawModels, ",") {
			tok = strings.TrimSpace(tok)
			if tok == "" {
				continue
			}
			if strings.Contains(tok, ".") && !strings.HasPrefix(tok, "http") {
				models = append(models, tok)
			} else if skuPattern.MatchString(tok) {
				skus = append(skus, tok)
			}
		}
		if len(models) == 0 && len(skus) == 0 {
			continue
		}
		var entities []string
		for _, e := range strings.Split(rawEntities, ",") {
			if e = strings.TrimSpace(e); e != "" {
				entities = append(entities, e)
			}
		}
		entries = append(entries, Entry{
			Source:    "XiaomiGateway3",
			Section:   section,
			Protocol:  sectionProtocol(section),
			Brand:     brand,
			Name:      name,
			Region:    detectRegion(name),
			SKUs:      skus,
			Models:    models,
			Entities:  entities,
			SourceURL: fmt.Sprintf("%s#L%d", Gateway3SourceBase, lineNo),
		})
	}
	if err := scanner.Err(); err != nil {
		return nil, err
	}
	return NewIndex(entries), nil
}

func NewIndex(entries []Entry) *Index {
	idx := &Index{
		Entries: entries,
		byModel: map[string][]Entry{},
		bySKU:   map[string][]Entry{},
	}
	for _, e := range entries {
		for _, m := range e.Models {
			k := strings.ToLower(m)
			idx.byModel[k] = append(idx.byModel[k], e)
		}
		for _, s := range e.SKUs {
			k := strings.ToLower(s)
			idx.bySKU[k] = append(idx.bySKU[k], e)
		}
	}
	return idx
}

// ByModel returns exact case-insensitive matches for a MIoT model identifier.
func (idx *Index) ByModel(model string) []Entry {
	if idx == nil {
		return nil
	}
	k := strings.ToLower(strings.TrimSpace(model))
	if k == "" {
		return nil
	}
	return append([]Entry(nil), idx.byModel[k]...)
}

// BySKU returns exact case-insensitive matches for a retail model (no O/0 auto-rewrite).
func (idx *Index) BySKU(sku string) []Entry {
	if idx == nil {
		return nil
	}
	k := strings.ToLower(strings.TrimSpace(sku))
	if k == "" {
		return nil
	}
	return append([]Entry(nil), idx.bySKU[k]...)
}

func sectionProtocol(section string) string {
	s := strings.ToLower(section)
	switch {
	case strings.Contains(s, "mesh"):
		return "蓝牙 Mesh"
	case strings.Contains(s, "ble"):
		return "低功耗蓝牙（BLE）"
	case strings.Contains(s, "zigbee"):
		return "Zigbee"
	case strings.Contains(s, "matter"):
		return "Matter"
	default:
		return ""
	}
}

func detectRegion(name string) string {
	for _, tok := range strings.Fields(strings.ToUpper(name)) {
		tok = strings.Trim(tok, "()（）,.")
		switch tok {
		case "CN", "EU", "US", "GL", "RU", "TW":
			return tok
		}
	}
	return ""
}
