package miot

import (
	"cmp"
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"time"
)

type Device struct {
	Model     string `json:"model"`
	Type      string `json:"type"`
	Version   int    `json:"version"`
	Timestamp int64  `json:"ts"`
	Status    string `json:"status"`
}

func Catalog(raw []byte) ([]Device, error) {
	var list struct{ Instances []Device }
	if err := json.Unmarshal(raw, &list); err != nil {
		return nil, err
	}
	seen := map[string]Device{}
	var result []Device
	for _, d := range list.Instances {
		if d.Status != "released" {
			continue
		}
		if strings.TrimSpace(d.Model) == "" || !ValidType(d.Type, "device") || d.Timestamp <= 0 || d.Version <= 0 {
			return nil, fmt.Errorf("invalid released entry: %q", d.Type)
		}
		if prev, ok := seen[d.Type]; ok {
			if prev != d {
				return nil, fmt.Errorf("conflicting entries for %s", d.Type)
			}
			continue
		}
		seen[d.Type] = d
		result = append(result, d)
	}
	if len(result) == 0 {
		return nil, fmt.Errorf("no released devices")
	}
	slices.SortFunc(result, func(a, b Device) int {
		return cmp.Or(cmp.Compare(a.Model, b.Model), cmp.Compare(a.Version, b.Version), cmp.Compare(a.Type, b.Type))
	})
	return result, nil
}

func ValidType(urn, kind string) bool {
	rest, ok := strings.CutPrefix(urn, "urn:miot-spec-v2:"+kind+":")
	if !ok && kind != "device" {
		rest, ok = strings.CutPrefix(urn, "urn:xiaomi-spec:"+kind+":")
	}
	name, id, found := strings.Cut(rest, ":")
	return ok && found && name != "" && id != "" && !strings.ContainsAny(urn, "?#&% \r\n\t")
}

type Member struct {
	IID         int      `json:"iid"`
	Type        string   `json:"type"`
	Description string   `json:"description,omitempty"`
	Access      []string `json:"access,omitempty"`
	Format      string   `json:"format,omitempty"`
}
type Edge struct {
	Kind       string `json:"kind"`
	SIID       int    `json:"siid"`
	Service    string `json:"service"`
	MemberKind string `json:"memberKind"`
	Member
}

func ParseSpec(raw []byte, urn string) ([]Edge, error) {
	var spec struct {
		Type     string
		Services []struct {
			IID                         int
			Type                        string
			Properties, Events, Actions []Member
		}
	}
	if err := json.Unmarshal(raw, &spec); err != nil {
		return nil, err
	}
	if spec.Type != urn || len(spec.Services) == 0 {
		return nil, fmt.Errorf("missing services or mismatched spec %q", spec.Type)
	}
	// Some released devices declare extensions in their own vendor namespace,
	// for example chuangmi-086ac1 uses urn:chuangmi-spec:service:...
	parts := strings.Split(urn, ":")
	vendor := ""
	if len(parts) > 5 {
		vendor, _, _ = strings.Cut(parts[5], "-")
	}
	validMember := func(value, kind string) bool {
		if ValidType(value, kind) {
			return true
		}
		suffix, ok := strings.CutPrefix(value, "urn:"+vendor+"-spec:")
		return vendor != "" && ok && ValidType("urn:miot-spec-v2:"+suffix, kind)
	}
	var edges []Edge
	services := map[int]bool{}
	for _, s := range spec.Services {
		if s.IID <= 0 || services[s.IID] || !validMember(s.Type, "service") {
			return nil, fmt.Errorf("invalid or repeated service %d", s.IID)
		}
		services[s.IID] = true
		for _, group := range []struct {
			kind  string
			items []Member
		}{{"property", s.Properties}, {"event", s.Events}, {"action", s.Actions}} {
			seen := map[int]bool{}
			for _, m := range group.items {
				if m.IID <= 0 || seen[m.IID] || !validMember(m.Type, group.kind) {
					return nil, fmt.Errorf("invalid or repeated %s %d/%d", group.kind, s.IID, m.IID)
				}
				seen[m.IID] = true
				edges = append(edges, Edge{"DECLARES", s.IID, s.Type, group.kind, m})
			}
		}
	}
	return edges, nil
}

type Source struct {
	URL      string    `json:"url"`
	Captured time.Time `json:"capturedAt"`
	Hash     string    `json:"sha256"`
}
type Details struct {
	Model  string `json:"model"`
	Type   string `json:"type"`
	Source Source `json:"source"`
	Edges  []Edge `json:"edges"`
}
type Batch struct {
	Review  string    `json:"reviewStatus"`
	Index   Source    `json:"index"`
	Devices []Device  `json:"devices"`
	Details []Details `json:"details"`
}
