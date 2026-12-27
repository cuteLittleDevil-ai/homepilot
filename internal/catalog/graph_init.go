package catalog

import (
	"context"
	"fmt"
	"os"
	"strings"

	"github.com/neo4j/neo4j-go-driver/v6/neo4j"
)

const graphDatabase = "homepilot"

// InitGraph never applies GRAPH TYPE SET to a pre-existing database.
// Run CREATE without IF NOT EXISTS or OR REPLACE, in an auto-commit session.
func InitGraph(ctx context.Context) error {
	var statements []string
	for _, path := range []string{"db/neo4j/001_graph_type.cypher", "db/neo4j/002_indexes.cypher"} {
		raw, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		stmt := strings.TrimSuffix(strings.TrimSpace(string(raw)), ";")
		if stmt == "" {
			return fmt.Errorf("empty statement in %s", path)
		}
		statements = append(statements, stmt)
	}
	driver, err := graphDriver()
	if err != nil {
		return err
	}
	defer driver.Close(ctx)

	sys := driver.NewSession(ctx, neo4j.SessionConfig{DatabaseName: "system"})
	defer sys.Close(ctx)
	result, err := sys.Run(ctx, "CYPHER 25 CREATE DATABASE "+graphDatabase+" WAIT 60 SECONDS", nil)
	if err != nil {
		return fmt.Errorf("create homepilot (requires a new database): %w", err)
	}
	// Cypher 25 reports WAIT progress as notifications, not result rows.
	if _, err := result.Consume(ctx); err != nil {
		return fmt.Errorf("create homepilot: %w", err)
	}
	status, err := sys.Run(ctx, "CYPHER 25 SHOW DATABASE "+graphDatabase+" YIELD currentStatus RETURN currentStatus", nil)
	if err != nil {
		return err
	}
	record, err := status.Single(ctx)
	if err != nil {
		return err
	}
	if current, _ := record.Get("currentStatus"); current != "online" {
		return fmt.Errorf("homepilot status %v, skipping schema setup", current)
	}

	session := driver.NewSession(ctx, neo4j.SessionConfig{DatabaseName: graphDatabase})
	defer session.Close(ctx)
	for i, stmt := range append(statements, "CALL db.awaitIndexes(60)") {
		res, err := session.Run(ctx, stmt, nil)
		if err == nil {
			_, err = res.Consume(ctx)
		}
		if err != nil {
			return fmt.Errorf("homepilot created, initialization step %d failed: %w", i+1, err)
		}
	}
	return nil
}
