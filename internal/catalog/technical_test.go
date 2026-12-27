package catalog

import (
	"encoding/json"

	"fmt"
	"testing"

	"github.com/cuteLittleDevil-ai/homepilot/internal/miot"
)

func TestTechnicalHints(t *testing.T) {
	d := miot.Device{Type: "urn:miot-spec-v2:device:switch:1", Model: "test.switch", Status: "released", Version: 1, Timestamp: 1}
	device, _ := json.Marshal(d)
	for _, tc := range []struct {
		name, kind string
		access     []string
		alter      func(*declaration)
		want       bool
	}{
		{"writable", "property", []string{"read", "write", "notify"}, nil, true},
		{"event", "event", nil, nil, true},
		{"action", "action", nil, nil, true},
		{"missing access", "property", nil, nil, false},
		{"unknown access", "property", []string{"execute"}, nil, false},
		{"duplicate access", "property", []string{"read", "read"}, nil, false},
		{"event with access", "event", []string{"write"}, nil, false},
		{"unsupported", "other", nil, nil, false},
		{"source", "action", nil, func(r *declaration) { r.Source += "?other" }, false},
		{"changed payload", "action", nil, func(r *declaration) { r.Digest = "" }, false},
		{"different channel", "action", nil, func(r *declaration) { r.Key += "2" }, false},
		{"rejected device", "action", nil, func(r *declaration) { r.Status = "rejected" }, false},
		{"approved device", "action", nil, func(r *declaration) { r.Status = "approved" }, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			edge := miot.Edge{Kind: "DECLARES", SIID: 2, Service: "urn:miot-spec-v2:service:switch:1", MemberKind: tc.kind, Member: miot.Member{IID: 1, Type: "urn:miot-spec-v2:" + tc.kind + ":on:1", Access: tc.access}}
			if tc.kind == "property" {
				edge.Format = "bool"
			}
			data, _ := json.Marshal(edge)
			r := declaration{Ref: Ref{"miot-test", fmt.Sprintf("%s/2/%s/1", d.Type, tc.kind)}, Data: data, Digest: hash(data), Device: device, DeviceDigest: hash(device), DeviceSource: origin + "instances?status=all", Source: origin + "instance?type=" + d.Type, Status: "pending"}
			if tc.alter != nil {
				tc.alter(&r)
			}
			if got := r.hint(); (got == "") != tc.want {
				t.Fatalf("unexpected result: %+v", got)
			}
		})
	}
}
