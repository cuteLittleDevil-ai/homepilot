package catalog

import (
	"context"
	"errors"
	"fmt"
	"os"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/neo4j/neo4j-go-driver/v6/neo4j"
	"github.com/neo4j/neo4j-go-driver/v6/neo4j/config"
)

var ErrVersion = errors.New("当前没有匹配的已发布版本")

type GraphCounts struct{ Models, Brands, Capabilities, Evidence, Declarations int64 }

func graphDriver() (neo4j.Driver, error) {
	path, port := ".secrets/neo4j_auth", "17687"
	mode := os.Getenv("HOMEPILOT_GRAPH")
	switch mode {
	case "", "docker":
	case "desktop":
		path, port = ".secrets/neo4j_desktop_password", "7687"
	default:
		return nil, errors.New("HOMEPILOT_GRAPH must be docker or desktop")
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	password := strings.TrimSuffix(strings.TrimSuffix(string(raw), "\n"), "\r")
	if mode != "desktop" {
		var ok bool
		password, ok = strings.CutPrefix(password, "neo4j/")
		if !ok {
			return nil, errors.New("invalid Docker Neo4j credentials file")
		}
	}
	if password == "" || strings.ContainsAny(password, "\r\n") {
		return nil, errors.New("expected a single Neo4j password")
	}
	host := "127.0.0.1"
	if os.Getenv("HOMEPILOT_ISOLATED") == "1" {
		port = "27687"
	} else if os.Getenv("HOMEPILOT_COMPOSE") == "1" && mode != "desktop" {
		host, port = "neo4j", "7687"
	}
	return neo4j.NewDriver("bolt://"+host+":"+port, neo4j.BasicAuth("neo4j", password, ""), func(c *config.Config) {
		c.MaxTransactionRetryTime = 3 * time.Second
		c.SocketConnectTimeout = 5 * time.Second
	})
}

// The row lock serializes retries per version. Neo4j commits first; a failed
// status update is safe to retry because every projected identity is stable.
func Sync(ctx context.Context, db *pgxpool.Pool, version int64) (GraphCounts, error) {
	var result GraphCounts
	var graphErr error
	err := pgx.BeginFunc(ctx, db, func(tx pgx.Tx) error {
		var id int64
		err := tx.QueryRow(ctx, "select release_id from catalog.catalog_versions where release_id=$1 for update", version).Scan(&id)
		if errors.Is(err, pgx.ErrNoRows) {
			return ErrVersion
		}
		if err != nil {
			return err
		}
		// Shared specifications have one evidence node but a citation and declaration per product.
		var models, edges, sources []map[string]any
		err = tx.QueryRow(ctx, `with declarations as (
   select i.variant_id,c.* from catalog.device_capabilities c join catalog.device_identifiers i using(release_id,spec_urn)
   where c.release_id=$1 and i.namespace='miot'
 ) select
   (select json_agg(t) from (select variant_id id,model_id model,display_name name,brand,coalesce(retail_model,'') sku,evidence_id evidence
    from catalog.devices where release_id=$1)t),
   (select json_agg(t) from (select c.variant_id id,c.spec_urn spec,siid::text,member_kind kind,iid::text,
    service_code||'.'||member_kind||'.'||member_code code,access,c.evidence_id evidence
    from declarations c)t),
   (select json_agg(t) from (select coalesce(d.variant_id,e.batch_id) id,e.evidence_id evidence,e.url,e.source_kind kind,e.locator
    from catalog.evidence e left join declarations d using(evidence_id)
    where e.release_id=$1 and e.source_kind<>'price_quote')t),
   (select count(*) from catalog.devices where release_id=$1),
   (select count(distinct brand) from catalog.devices where release_id=$1),
   (select count(distinct (service_code,member_kind,member_code)) from catalog.device_capabilities where release_id=$1),
   (select count(*) from catalog.evidence where release_id=$1 and source_kind<>'price_quote'),
   (select count(*) from declarations)`, id).Scan(&models, &edges, &sources, &result.Models, &result.Brands, &result.Capabilities, &result.Evidence, &result.Declarations)
		if err != nil {
			return err
		}
		graphErr = project(ctx, id, models, edges, sources, result)
		status := "ready"
		if graphErr != nil {
			status = "failed"
		}
		_, err = tx.Exec(ctx, "update catalog.catalog_versions set graph_status=$2 where release_id=$1", id, status)
		return err
	})
	if err != nil {
		return result, err
	}
	return result, graphErr
}

func project(ctx context.Context, id int64, models, edges, sources []map[string]any, expected GraphCounts) error {
	if len(models) == 0 || len(sources) < len(models)+len(edges) || len(sources) > 2*len(models)+len(edges) {
		return errors.New("incomplete catalog projection")
	}
	driver, err := graphDriver()
	if err != nil {
		return err
	}
	defer driver.Close(ctx)
	session := driver.NewSession(ctx, neo4j.SessionConfig{DatabaseName: graphDatabase})
	defer session.Close(ctx)
	_, err = neo4j.ExecuteWrite(ctx, session, func(tx neo4j.ManagedTransaction) (bool, error) {
		for _, q := range []struct {
			query string
			rows  []map[string]any
		}{
			{`UNWIND $rows AS x
    MERGE (m:Model {version:$v,variantId:x.id})
    SET m.modelId=x.model,m.name=x.name,m.sku=x.sku
    MERGE (b:Brand {version:$v,brandId:x.brand})
    MERGE (m)-[r:OF_BRAND {version:$v}]->(b)
    SET r.evidenceId=x.evidence RETURN count(r)`, models},
			{`UNWIND $rows AS x MATCH (m:Model {version:$v,variantId:x.id})
    MERGE (e:Evidence {version:$v,evidenceId:x.evidence})
    SET e.url=x.url,e.kind=x.kind,e.locator=x.locator
    MERGE (m)-[r:CITES {version:$v,factId:x.evidence}]->(e) RETURN count(r)`, sources},
			{`UNWIND $rows AS x MATCH (m:Model {version:$v,variantId:x.id})
    MATCH (m)-[:CITES {version:$v}]->(:Evidence {version:$v,evidenceId:x.evidence})
    MERGE (c:Capability {version:$v,capabilityId:x.code})
    MERGE (m)-[r:DECLARES {version:$v,specUrn:x.spec,siid:toInteger(x.siid),memberKind:x.kind,iid:toInteger(x.iid)}]->(c)
    SET r.access=x.access,r.evidenceId=x.evidence RETURN count(r)`, edges},
		} {
			if len(q.rows) == 0 {
				continue
			}
			res, err := tx.Run(ctx, "CYPHER 25 "+q.query, map[string]any{"v": id, "rows": q.rows})
			if err != nil {
				return false, err
			}
			record, err := res.Single(ctx)
			if err != nil {
				return false, err
			}
			if record.Values[0] != int64(len(q.rows)) {
				return false, errors.New("missing or duplicate graph reference")
			}
		}
		res, err := tx.Run(ctx, `CYPHER 25 RETURN
    COUNT {(:Model {version:$v})}, COUNT {(:Brand {version:$v})}, COUNT {(:Capability {version:$v})},
    COUNT {(:Evidence {version:$v})}, COUNT {(:Model {version:$v})-[:DECLARES {version:$v}]->(:Capability {version:$v})},
    COUNT {(:Model {version:$v})-[:CITES {version:$v}]->(:Evidence {version:$v})},
    COUNT {(:Model {version:$v})-[:OF_BRAND {version:$v}]->(:Brand {version:$v})}`, map[string]any{"v": id})
		if err != nil {
			return false, err
		}
		r, err := res.Single(ctx)
		if err != nil {
			return false, err
		}
		for i, n := range []int64{expected.Models, expected.Brands, expected.Capabilities, expected.Evidence, expected.Declarations, int64(len(sources)), expected.Models} {
			if r.Values[i] != n {
				return false, fmt.Errorf("graph count mismatch at %d", i)
			}
		}
		return true, nil
	})
	return err
}

// ReadGraph follows only version-matched declarations with a cited source.
func ReadGraph(ctx context.Context, version int64, id string) (map[string]any, error) {
	driver, err := graphDriver()
	if err != nil {
		return nil, err
	}
	defer driver.Close(ctx)
	session := driver.NewSession(ctx, neo4j.SessionConfig{DatabaseName: graphDatabase, AccessMode: neo4j.AccessModeRead})
	defer session.Close(ctx)
	return neo4j.ExecuteRead(ctx, session, func(tx neo4j.ManagedTransaction) (map[string]any, error) {
		res, err := tx.Run(ctx, `CYPHER 25 MATCH (m:Model {version:$v,variantId:$id})-[:OF_BRAND {version:$v}]->(b:Brand {version:$v})
  MATCH (m)-[:CITES {version:$v}]->(device:Evidence {version:$v})
  WHERE device.kind IN ['device','shop_product']
  OPTIONAL MATCH (m)-[r:DECLARES {version:$v}]->(a:Capability {version:$v}),
                 (m)-[:CITES {version:$v}]->(e:Evidence {version:$v})
  WHERE e.evidenceId=r.evidenceId
  WITH m,b,device,r,a,e ORDER BY r.siid,r.iid,r.memberKind
  RETURN m.modelId AS model,m.name AS name,m.sku AS sku,b.brandId AS brand,device.kind AS kind,device.url AS url,coalesce(r.specUrn,device.locator) AS spec,
  collect(CASE WHEN r IS NULL THEN null ELSE {kind:r.memberKind,siid:r.siid,iid:r.iid,code:a.capabilityId,access:r.access,url:e.url,status:'published'} END) AS members`, map[string]any{"v": version, "id": id})
		if err != nil {
			return nil, err
		}
		records, err := res.Collect(ctx)
		if err != nil || len(records) == 0 {
			return nil, err
		}
		if len(records) != 1 {
			return nil, errors.New("ambiguous model")
		}
		return records[0].AsMap(), nil
	})
}
