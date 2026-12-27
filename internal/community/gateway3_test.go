package community

import (
	"strings"
	"testing"
)

func TestParseAndLookupGateway3(t *testing.T) {
	sample := `# Supported devices

## Supported Gateways

|Brand|Name|Model|Entities|
|---|---|---|---|
|Xiaomi|Multimode Gateway 2 CN|DMWG03LM, lumi.gateway.mcn001|command, data, led, action|

## Supported Xiaomi Mesh

|Brand|Name|Model|Entities|
|---|---|---|---|
|Xiaomi|Switch Pro Single|XMQBKG04LM, xiaomi.switch.pro1|channel_1, led|
|Xiaomi|Occupancy Sensor|XMOSB01XS, xiaomi.sensor_occupy.03|occupancy, illuminance|
`
	idx, err := ParseGateway3(strings.NewReader(sample))
	if err != nil {
		t.Fatal(err)
	}
	if len(idx.Entries) != 3 {
		t.Fatalf("got %d entries, want 3", len(idx.Entries))
	}
	hits := idx.ByModel("xiaomi.switch.pro1")
	if len(hits) != 1 || hits[0].Protocol != "蓝牙 Mesh" || len(hits[0].SKUs) != 1 || hits[0].SKUs[0] != "XMQBKG04LM" {
		t.Fatalf("unexpected model match: %+v", hits)
	}
	if !strings.HasSuffix(hits[0].SourceURL, "#L13") {
		t.Fatalf("unexpected source URL: %s", hits[0].SourceURL)
	}
	skuHits := idx.BySKU("dmwg03lm")
	if len(skuHits) != 1 || skuHits[0].Region != "CN" || skuHits[0].Models[0] != "lumi.gateway.mcn001" {
		t.Fatalf("unexpected sku match: %+v", skuHits)
	}
	// Must not rewrite O/0 silently.
	if got := idx.BySKU("XMQBKGO4LM"); len(got) != 0 {
		t.Fatalf("must not fuzzy-rewrite O/0, got %+v", got)
	}
}
