package catalog

import (
	"context"
	"errors"
	"time"

	"github.com/neo4j/neo4j-go-driver/v6/neo4j"
)

const lightDatabase = "homepilot-light"

// SyncLight projects one immutable GraphML revision. The marker, nodes and
// relationships commit together. A retry never overwrites a prior graph.
func SyncLight(ctx context.Context, snapshot, revision string, built time.Time, nodes, edges []map[string]any) error {
	driver, err := graphDriver()
	if err != nil {
		return err
	}
	defer driver.Close(ctx)
	session := driver.NewSession(ctx, neo4j.SessionConfig{DatabaseName: lightDatabase})
	defer session.Close(ctx)
	_, err = neo4j.ExecuteWrite(ctx, session, func(tx neo4j.ManagedTransaction) (bool, error) {
		params := map[string]any{"revision": revision, "snapshot": snapshot, "built": built.UnixMilli(), "nodes": len(nodes), "edges": len(edges)}
		res, err := tx.Run(ctx, `MATCH (s:LightSnapshot {revision:$revision}) RETURN count(s)`, params)
		if err != nil {
			return false, err
		}
		rec, err := res.Single(ctx)
		if err != nil {
			return false, err
		}
		if rec.Values[0] == int64(1) {
			return false, nil
		}
		for _, step := range []struct {
			rows  []map[string]any
			query string
		}{
			{nodes, `UNWIND $rows AS row
    CREATE (n:LightEntity {revision:$revision,snapshot:$snapshot,name:row.name,
     entityType:row.kind,description:row.description,sourceIds:row.chunks})
    RETURN count(n)`},
			{edges, `UNWIND $rows AS row
    MATCH (a:LightEntity {revision:$revision,name:row.source})
    MATCH (b:LightEntity {revision:$revision,name:row.target})
    CREATE (a)-[r:RELATED {revision:$revision,snapshot:$snapshot,keywords:row.kind,
     description:row.description,weight:row.weight,sourceIds:row.chunks}]->(b)
    RETURN count(r)`},
		} {
			params["rows"] = step.rows
			result, err := tx.Run(ctx, step.query, params)
			if err != nil {
				return false, err
			}
			record, err := result.Single(ctx)
			if err != nil {
				return false, err
			}
			if record.Values[0] != int64(len(step.rows)) {
				return false, errors.New("incomplete LightRAG projection")
			}
		}
		delete(params, "rows")
		res, err = tx.Run(ctx, `CREATE (:LightSnapshot {revision:$revision,snapshot:$snapshot,
    builtAt:datetime({epochMillis:$built}),syncedAt:datetime(),nodes:$nodes,edges:$edges})`, params)
		if err != nil {
			return false, err
		}
		_, err = res.Consume(ctx)
		return true, err
	})
	return err
}
