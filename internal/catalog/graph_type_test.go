package catalog

import (
	"errors"
	"os"
	"testing"

	"github.com/neo4j/neo4j-go-driver/v6/neo4j"
)

// Run only on a disposable Enterprise graph initialized from db/neo4j.
// The test writes a small fixture on the isolated Bolt port and leaves it for inspection.
func TestGraphTypeIntegration(t *testing.T) {
	if os.Getenv("HOMEPILOT_ISOLATED") != "1" || os.Getenv("HOMEPILOT_GRAPH_FIXTURE") != "1" {
		t.Skip("requires disposable graph on 27687")
	}
	t.Chdir("../..")
	ctx := t.Context()
	driver, err := graphDriver()
	if err != nil {
		t.Fatal(err)
	}
	defer driver.Close(ctx)
	session := driver.NewSession(ctx, neo4j.SessionConfig{DatabaseName: graphDatabase})
	defer session.Close(ctx)
	const v int64 = -25
	models := []map[string]any{{"id": "test", "model": "demo.switch", "name": "Test", "sku": "TEST", "brand": "Demo", "evidence": "binding"}}
	var sources, edges []map[string]any
	for _, key := range []string{"binding", "device", "2", "3"} {
		sources = append(sources, map[string]any{"id": "test", "evidence": key, "kind": "fixture", "url": "https://example.org/" + key, "locator": key})
	}
	for _, channel := range []string{"2", "3"} {
		edges = append(edges, map[string]any{"id": "test", "spec": "test", "siid": channel, "kind": "property", "iid": "1", "code": "switch.property.on", "access": []string{"read", "write"}, "evidence": channel})
	}
	for range 2 {
		if err := project(ctx, v, models, edges, sources, GraphCounts{Models: 1, Brands: 1, Capabilities: 1, Evidence: 4, Declarations: 2}); err != nil {
			t.Fatal(err)
		}
	}
	graph, err := ReadGraph(ctx, v, "test")
	if err != nil {
		t.Fatal(err)
	}
	members, ok := graph["members"].([]any)
	if !ok || len(members) != 2 || members[1].(map[string]any)["siid"] != int64(3) {
		t.Fatal(graph)
	}
	for name, stmt := range map[string]string{
		"duplicate":        "CREATE (:Brand {version:-25,brandId:'Demo'})",
		"missing-key":      "CREATE (:Brand {version:-25})",
		"wrong-type":       "CREATE (:Brand {version:'-25',brandId:'bad'})",
		"missing-name":     "CREATE (:Model {version:-25,variantId:'bad',sku:'x',modelId:'x'})",
		"wrong-source":     "CREATE (:Capability {version:-25,capabilityId:'a'})-[:OF_BRAND {version:-25,evidenceId:'x'}]->(:Brand {version:-25,brandId:'a'})",
		"wrong-target":     "MATCH (m:Model {version:-25,variantId:'test'}) CREATE (m)-[:OF_BRAND {version:-25,evidenceId:'x'}]->(:Capability {version:-25,capabilityId:'b'})",
		"missing-evidence": "MATCH (m:Model {version:-25,variantId:'test'}) CREATE (m)-[:OF_BRAND {version:-25}]->(:Brand {version:-25,brandId:'b'})",
	} {
		t.Run(name, func(t *testing.T) {
			result, err := session.Run(ctx, "CYPHER 25 "+stmt, nil)
			if err == nil {
				_, err = result.Consume(ctx)
			}
			dbErr, ok := errors.AsType[*neo4j.Neo4jError](err)
			if !ok || dbErr.Code != "Neo.ClientError.Schema.ConstraintValidationFailed" {
				t.Fatalf("expected constraint violation, got %v", err)
			}
		})
	}
}
