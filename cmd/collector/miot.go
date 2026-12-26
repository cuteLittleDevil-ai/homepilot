package main

import (
	"cmp"
	"encoding/json"
	"fmt"
	"slices"
	"strings"
)

type device struct {
	Model     string `json:"model"`
	Type      string `json:"type"`
	Version   int    `json:"version"`
	Timestamp int64  `json:"ts"`
	Status    string `json:"status"`
}

func catalog(raw []byte) ([]device, error) {
	var list struct{ Instances []device }
	if err := json.Unmarshal(raw, &list); err != nil {
		return nil, err
	}
	seen := map[string]device{}
	var result []device
	for _, d := range list.Instances {
		if d.Status != "released" {
			continue
		}
		if strings.TrimSpace(d.Model) == "" || !validType(d.Type, "device") || d.Timestamp <= 0 || d.Version <= 0 {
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
	slices.SortFunc(result, func(a, b device) int {
		return cmp.Or(cmp.Compare(a.Model, b.Model), cmp.Compare(a.Version, b.Version), cmp.Compare(a.Type, b.Type))
	})
	return result, nil
}

func validType(urn, kind string) bool {
	rest, ok := strings.CutPrefix(urn, "urn:miot-spec-v2:"+kind+":")
	if !ok && kind != "device" {
		rest, ok = strings.CutPrefix(urn, "urn:xiaomi-spec:"+kind+":")
	}
	name, id, found := strings.Cut(rest, ":")
	return ok && found && name != "" && id != "" && !strings.ContainsAny(urn, "?#&% \r\n\t")
}

type member struct {
	IID         int      `json:"iid"`
	Type        string   `json:"type"`
	Description string   `json:"description,omitempty"`
	Access      []string `json:"access,omitempty"`
	Format      string   `json:"format,omitempty"`
}
type edge struct {
	Kind       string `json:"kind"`
	SIID       int    `json:"siid"`
	Service    string `json:"service"`
	MemberKind string `json:"memberKind"`
	member
}

func parseSpec(raw []byte, urn string) ([]edge, error) {
	var spec struct {
		Type     string
		Services []struct {
			IID                         int
			Type                        string
			Properties, Events, Actions []member
		}
	}
	if err := json.Unmarshal(raw, &spec); err != nil {
		return nil, err
	}
	if spec.Type != urn || len(spec.Services) == 0 {
		return nil, fmt.Errorf("missing services or mismatched spec %q", spec.Type)
	}
	var edges []edge
	services := map[int]bool{}
	for _, s := range spec.Services {
		if s.IID <= 0 || services[s.IID] || !validType(s.Type, "service") {
			return nil, fmt.Errorf("invalid or repeated service %d", s.IID)
		}
		services[s.IID] = true
		for _, group := range []struct {
			kind  string
			items []member
		}{{"property", s.Properties}, {"event", s.Events}, {"action", s.Actions}} {
			seen := map[int]bool{}
			for _, m := range group.items {
				if m.IID <= 0 || seen[m.IID] || !validType(m.Type, group.kind) {
					return nil, fmt.Errorf("invalid or repeated %s %d/%d", group.kind, s.IID, m.IID)
				}
				seen[m.IID] = true
				edges = append(edges, edge{"DECLARES", s.IID, s.Type, group.kind, m})
			}
		}
	}
	return edges, nil
}
