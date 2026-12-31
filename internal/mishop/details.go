package mishop

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"html"
	"os"
	"path/filepath"
	"regexp"
	"strings"
)

type PageText struct {
	URL       string `json:"url"`
	Text      string `json:"text"`
	ImageHash string `json:"imageHash,omitempty"`
	Position  int    `json:"position,omitempty"`
}

func Digest(b []byte) string { return fmt.Sprintf("%x", sha256.Sum256(b)) }

func RawDetail(dir, digest string) ([]byte, error) {
	if b, err := hex.DecodeString(digest); err != nil || len(b) != sha256.Size {
		return nil, fmt.Errorf("invalid product digest")
	}
	raw, err := os.ReadFile(filepath.Join(dir, "raw", digest+".json"))
	if os.IsNotExist(err) && dir == DefaultDir && os.Getenv("HOMEPILOT_COMPOSE") == "1" {
		// The deployment mounts an initially empty collector directory.
		raw, err = os.ReadFile(filepath.Join("db", "seed", "raw", digest+".json"))
	}
	if err != nil {
		return nil, err
	}
	if Digest(raw) != digest {
		return nil, fmt.Errorf("product digest mismatch")
	}
	return raw, nil
}

// Detail is product-family copy, never a reviewed MIoT capability.
type Detail struct {
	Family string
	Goods  map[int64]bool
	Pages  []PageText
}

var markup = regexp.MustCompile(`</?[a-zA-Z][^>]*>`)

func description(s string) string {
	return strings.Join(strings.Fields(html.UnescapeString(markup.ReplaceAllString(s, " "))), " ")
}

func ReadDetail(dir, digest string) (Detail, error) {
	var result Detail
	raw, err := RawDetail(dir, digest)
	if err != nil {
		return result, err
	}
	var r productResponse
	if err := json.Unmarshal(raw, &r); err != nil {
		return result, err
	}
	p := r.Data.Product
	if r.Code != 200 || p.ID <= 0 || p.Name == "" {
		return result, fmt.Errorf("invalid product detail")
	}
	result.Family = p.Name
	result.Goods = make(map[int64]bool)
	for _, g := range r.Data.Goods {
		result.Goods[g.Info.GoodsID] = true
	}
	if text := description(p.Description); text != "" {
		result.Pages = append(result.Pages, PageText{URL: BuyURL(p.ID), Text: text})
	}
	data, err := os.ReadFile(filepath.Join(dir, "ocr", digest+".json"))
	if os.IsNotExist(err) {
		return result, nil
	}
	if err != nil {
		return result, err
	}
	var pages []PageText
	urls := DetailImages(raw)
	if json.Unmarshal(data, &pages) != nil || len(pages) != len(urls) {
		return result, fmt.Errorf("incomplete OCR page")
	}
	for i, page := range pages {
		hash, err := hex.DecodeString(page.ImageHash)
		if page.URL != urls[i] || page.Position != i+1 || err != nil || len(hash) != sha256.Size {
			return result, fmt.Errorf("invalid OCR provenance at image %d", i+1)
		}
		if page.Text != "" {
			result.Pages = append(result.Pages, page)
		}
	}
	return result, nil
}
