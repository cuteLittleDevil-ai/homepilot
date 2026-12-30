package catalog

import (
	"context"
	"encoding/hex"
	"encoding/json"
	"errors"
	"maps"
	"strconv"
	"strings"

	"github.com/neo4j/neo4j-go-driver/v6/neo4j"
)

type GraphQuery struct {
	Route, Model  string
	Codes, Hybrid []string
	Limit         int
}

// Only declarations backed by a citation from the same model and snapshot count.
// Model lookup keeps a known product even when the requested declaration is absent.
// A published model cites its binding or shop record. Only preview evidence
// carries the vector index digest and snapshot locator.
const productEvidence = `
 MATCH (m:Model {version:$v})-[:CITES {version:$v}]->(p:Evidence {version:$v})
 WHERE ($v>0 AND p.kind IN ['binding','shop_product'])
    OR ($v<0 AND p.kind='rag-product' AND p.locator=$snapshot)`

const modelLookup = `CYPHER 25
` + productEvidence + `
 WITH m,p WHERE toLower(m.modelId)=$model
 OPTIONAL MATCH (m)-[r:DECLARES {version:$v}]->(a:Capability {version:$v}),
 (m)-[:CITES {version:$v}]->(e:Evidence {version:$v,kind:'capability'})
 WHERE e.evidenceId=r.evidenceId AND (size($codes)=0 OR last(split(a.capabilityId,'.')) IN $codes)
 WITH m,p,a,e,r ORDER BY a.capabilityId,r.siid,r.iid
 WITH m,p,collect(CASE WHEN e IS NULL THEN null ELSE {capability:a.capabilityId,key:e.locator,url:e.url} END) AS edges,
 head([i IN range(0,size($hybrid)-1) WHERE $hybrid[i]=m.variantId | i+1]) AS hybridRank
 RETURN p.evidenceId AS digest,m.variantId AS id,m.name AS name,m.modelId AS model,m.sku AS sku,p.url AS url,edges,hybridRank
 ORDER BY size(edges) DESC, hybridRank ASC, id ASC LIMIT $limit`

func CapabilityPaths(ctx context.Context, version int64, snapshot string, q GraphQuery, begin func(string)) ([]map[string]any, error) {
	if version > 0 {
		// Hybrid ranks belong to the collection snapshot, never a published release.
		q.Hybrid = []string{}
		snapshot = ""
	}
	begin("driver")
	driver, err := graphDriver()
	if err != nil {
		return nil, err
	}
	defer driver.Close(ctx)
	session := driver.NewSession(ctx, neo4j.SessionConfig{DatabaseName: graphDatabase, AccessMode: neo4j.AccessModeRead})
	defer session.Close(ctx)
	begin("transaction")
	rows, err := neo4j.ExecuteRead(ctx, session, func(tx neo4j.ManagedTransaction) ([]map[string]any, error) {
		begin("snapshot")
		defer begin("finish")
		ready, err := tx.Run(ctx, `CYPHER 25 `+productEvidence+` RETURN p LIMIT 1`, map[string]any{"v": version, "snapshot": snapshot})
		if err != nil {
			return nil, err
		}
		if !ready.Next(ctx) {
			if ready.Err() != nil {
				return nil, ready.Err()
			}
			return nil, ErrPreviewMissing
		}
		if _, err = ready.Consume(ctx); err != nil {
			return nil, err
		}
		params := map[string]any{"v": version, "snapshot": snapshot, "codes": q.Codes, "hybrid": q.Hybrid, "limit": q.Limit, "model": q.Model, "shared": []string{}}
		run := func(query string) ([]map[string]any, error) {
			res, err := tx.Run(ctx, query, params)
			if err != nil {
				return nil, err
			}
			begin("records")
			rows := make([]map[string]any, 0, q.Limit)
			for res.Next(ctx) {
				row := res.Record().AsMap()
				if version > 0 {
					delete(row, "digest")
				}
				rows = append(rows, row)
			}
			return rows, res.Err()
		}
		if q.Model == "" {
			begin("paths")
			return run(capabilityLookup)
		}
		begin("model")
		seeds, err := run(modelLookup)
		if err != nil || q.Route != "related" || len(seeds) == 0 {
			return seeds, err
		}
		begin("expand")
		shared := map[string]map[string]any{}
		ids := []string{}
		for _, seed := range seeds {
			for _, raw := range seed["edges"].([]any) {
				edge := raw.(map[string]any)
				code := edge["capability"].(string)
				if strings.HasPrefix(code, "device-information.") || shared[code] != nil {
					continue
				}
				ids = append(ids, code)
				shared[code] = map[string]any{"key": edge["key"], "url": edge["url"], "id": seed["id"]}
				if version < 0 {
					shared[code]["digest"] = seed["digest"]
				}
			}
		}
		if len(ids) == 0 {
			return []map[string]any{}, nil
		}
		params["shared"] = ids
		begin("paths")
		matches, err := run(capabilityLookup)
		if err != nil {
			return nil, err
		}
		begin("evidence")
		for _, m := range matches {
			for _, raw := range m["edges"].([]any) {
				edge := raw.(map[string]any)
				edge["source"] = maps.Clone(shared[edge["capability"].(string)])
			}
		}
		return matches, nil
	})
	return rows, err
}

const capabilityLookup = `CYPHER 25
 MATCH (m:Model {version:$v})-[r:DECLARES {version:$v}]->(a:Capability {version:$v})
 WHERE ($model='' AND last(split(a.capabilityId,'.')) IN $codes)
 OR ($model<>'' AND toLower(m.modelId)<>$model AND a.capabilityId IN $shared)
 MATCH (m)-[:CITES {version:$v}]->(e:Evidence {version:$v,kind:'capability'})
 WHERE e.evidenceId = r.evidenceId
` + productEvidence + `
 WITH m,p, CASE WHEN $model='' THEN last(split(a.capabilityId,'.')) ELSE a.capabilityId END AS code, a,r,e ORDER BY a.capabilityId,r.siid,r.iid
 WITH m,p,code,head(collect({capability:a.capabilityId,key:e.locator,url:e.url})) AS edge
 ORDER BY code
 WITH m,p,collect(edge) AS edges,
 head([i IN range(0,size($hybrid)-1) WHERE $hybrid[i]=m.variantId | i+1]) AS hybridRank
 RETURN p.evidenceId AS digest,m.variantId AS id,m.name AS name,m.modelId AS model,m.sku AS sku,p.url AS url,edges,hybridRank
 ORDER BY size(edges) DESC, hybridRank ASC, id ASC LIMIT $limit`

var ErrPreviewMissing = errors.New("preview snapshot not built")

func PreviewVersion(snapshot string) (int64, error) {
	if _, err := hex.DecodeString(snapshot); err != nil || len(snapshot) != 64 {
		return 0, errors.New("invalid snapshot")
	}
	n, err := strconv.ParseInt(snapshot[:15], 16, 64)
	if err != nil || n < 0 {
		return 0, errors.New("invalid snapshot")
	}
	return -1000 - n, nil
}

// BuildRAGGraph writes only reviewed evidence from the same input sent to /index.
func BuildRAGGraph(ctx context.Context, version int64, snapshot string, raw, hashes json.RawMessage) error {
	v, err := PreviewVersion(snapshot)
	if err != nil || v != version {
		return errors.New("invalid preview version")
	}
	var products []struct {
		ID, Model, Name, SKU, URL string
		Members                   []struct{ Key, Code, Service, Kind, URL string }
	}
	var versions map[string]string
	if json.Unmarshal(raw, &products) != nil || json.Unmarshal(hashes, &versions) != nil || len(products) == 0 {
		return errors.New("invalid graph input")
	}
	rows := make([]map[string]any, 0, len(products))
	edges := []map[string]any{}
	for _, p := range products {
		if versions[p.ID] == "" {
			return errors.New("missing product version")
		}
		rows = append(rows, map[string]any{"id": p.ID, "model": p.Model, "name": p.Name, "sku": p.SKU, "url": p.URL, "digest": versions[p.ID]})
		for _, m := range p.Members {
			parts := strings.Split(m.Key, "/")
			if len(parts) != 4 || parts[2] != m.Kind {
				return errors.New("invalid declaration")
			}
			edges = append(edges, map[string]any{"id": p.ID, "key": m.Key, "url": m.URL, "code": m.Service + "." + m.Kind + "." + m.Code, "spec": parts[0], "siid": parts[1], "kind": m.Kind, "iid": parts[3]})
		}
	}
	driver, err := graphDriver()
	if err != nil {
		return err
	}
	defer driver.Close(ctx)
	session := driver.NewSession(ctx, neo4j.SessionConfig{DatabaseName: graphDatabase})
	defer session.Close(ctx)
	_, err = neo4j.ExecuteWrite(ctx, session, func(tx neo4j.ManagedTransaction) (bool, error) {
		check, err := tx.Run(ctx, `CYPHER 25 MATCH (n {version:$v}) RETURN count(n), count(CASE WHEN n:Evidence AND n.kind='rag-product' AND n.locator=$snapshot THEN 1 END)`, map[string]any{"v": v, "snapshot": snapshot})
		if err != nil {
			return false, err
		}
		record, err := check.Single(ctx)
		if err != nil {
			return false, err
		}
		if record.Values[0] != int64(0) {
			if record.Values[1] == int64(len(rows)) {
				return true, nil
			}
			return false, errors.New("preview version occupied")
		}
		for _, step := range []struct {
			query string
			data  []map[string]any
		}{
			{`UNWIND $rows AS x
 CREATE (m:Model {version:$v,variantId:x.id,modelId:x.model,name:x.name,sku:x.sku})
 CREATE (p:Evidence {version:$v,evidenceId:x.digest,kind:'rag-product',locator:$snapshot,url:x.url})
 CREATE (m)-[:CITES {version:$v,factId:x.digest}]->(p) RETURN count(m)`, rows},
			{`UNWIND $rows AS x MATCH (m:Model {version:$v,variantId:x.id})
 MERGE (a:Capability {version:$v,capabilityId:x.code})
 CREATE (e:Evidence {version:$v,evidenceId:x.id+'/'+x.key,kind:'capability',locator:x.key,url:x.url})
 CREATE (m)-[:CITES {version:$v,factId:e.evidenceId}]->(e)
 CREATE (m)-[r:DECLARES {version:$v,specUrn:x.spec,siid:toInteger(x.siid),iid:toInteger(x.iid),memberKind:x.kind,evidenceId:e.evidenceId}]->(a)
 RETURN count(r)`, edges},
		} {
			res, err := tx.Run(ctx, "CYPHER 25 "+step.query, map[string]any{"v": v, "snapshot": snapshot, "rows": step.data})
			if err != nil {
				return false, err
			}
			rec, err := res.Single(ctx)
			if err != nil {
				return false, err
			}
			if rec.Values[0] != int64(len(step.data)) {
				return false, errors.New("incomplete preview graph")
			}
		}
		return true, nil
	})
	return err
}

// ReleaseMembers returns only declaration codes backed by each product's own
// evidence. Include products with no declarations for name and price searches.
func ReleaseMembers(ctx context.Context, version int64) (map[string][]string, error) {
	if version <= 0 {
		return nil, ErrVersion
	}
	driver, err := graphDriver()
	if err != nil {
		return nil, err
	}
	defer driver.Close(ctx)
	result, err := neo4j.ExecuteQuery(ctx, driver, "CYPHER 25 "+productEvidence+`
 OPTIONAL MATCH (m)-[r:DECLARES {version:$v}]->(a:Capability {version:$v}),
                (m)-[:CITES {version:$v}]->(e:Evidence {version:$v,kind:'capability'})
 WHERE e.evidenceId=r.evidenceId
 RETURN m.variantId,collect(DISTINCT last(split(a.capabilityId,'.')))`,
		map[string]any{"v": version, "snapshot": ""}, neo4j.EagerResultTransformer, neo4j.ExecuteQueryWithDatabase(graphDatabase), neo4j.ExecuteQueryWithReadersRouting())
	if err != nil {
		return nil, err
	}
	members := make(map[string][]string, len(result.Records))
	for _, r := range result.Records {
		id := r.Values[0].(string)
		members[id] = nil
		for _, code := range r.Values[1].([]any) {
			members[id] = append(members[id], code.(string))
		}
	}
	return members, nil
}
