package catalog

import (
	"io"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/cuteLittleDevil-ai/homepilot/internal/miot"
)

type specTransport func(*http.Request) (*http.Response, error)

func (f specTransport) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func TestLinkedSpecFetch(t *testing.T) {
	const urn = "urn:miot-spec-v2:device:light:0000A001:philips-pceil:1"
	d := miot.Device{Model: "philips.light.pceil", Type: urn, Status: "released"}
	const service = `{"iid":1,"type":"urn:philips-spec:service:light:1","properties":[{"iid":2,"type":"urn:philips-spec:property:on:2"}]}`
	const spec = `{"type":"` + urn + `","services":[` + service + `]}`
	for _, tc := range []struct {
		body   string
		status int
		valid  bool
	}{
		{spec, 200, true}, {spec, 503, false}, {"{}", 200, false},
		{strings.Replace(spec, "philips-spec", "other-spec", 1), 200, false},
		{strings.Replace(spec, service, service+","+service, 1), 200, false},
		{strings.Replace(spec, urn, "wrong", 1), 200, false},
	} {
		client := &http.Client{Transport: specTransport(func(r *http.Request) (*http.Response, error) {
			if r.URL.String() != origin+"instance?type="+urn {
				t.Fatal(r.URL)
			}
			return &http.Response{StatusCode: tc.status, Body: io.NopCloser(strings.NewReader(tc.body))}, nil
		})}
		items, err := fetchSpec(t.Context(), client, d, time.Now())
		if !tc.valid {
			if err == nil || len(items) > 0 {
				t.Fatal("invalid spec imported", tc)
			}
			continue
		}
		if err != nil || len(items) != 2 || items[0].Batch != items[1].Batch || items[1].Key != urn+"/1/property/2" || items[1].URL != origin+"instance?type="+urn {
			t.Fatal(items, err)
		}
	}
}
