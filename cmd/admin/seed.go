package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"time"

	"github.com/cuteLittleDevil-ai/homepilot/internal/catalog"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

// Only an unfinished import owned by this bootstrap may resume graph/index work.
const seedPending = "homepilot-seed-v2:initializing"

func bootstrap(db *pgxpool.Pool) error {
	if os.Getenv("HOMEPILOT_COMPOSE") != "1" || os.Getenv("HOMEPILOT_ISOLATED") == "1" || os.Getenv("HOMEPILOT_GRAPH") == "desktop" {
		return errors.New("内置数据仅适用于独立 Compose 部署")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Minute)
	defer cancel()
	// Keep the index lock across the separate commits needed by catalog.Sync.
	guard, err := db.Begin(ctx)
	if err != nil {
		return err
	}
	defer guard.Rollback(context.Background())
	if locked, err := lockIndex(ctx, guard); err != nil {
		return err
	} else if !locked {
		return errors.New("另一个实例正在初始化或同步索引")
	}
	var resume bool
	err = pgx.BeginFunc(ctx, db, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, "lock table catalog.catalog_versions, catalog.collection_items, catalog.rag_outbox in share row exclusive mode"); err != nil {
			return err
		}
		var populated bool
		if err := tx.QueryRow(ctx, `select exists(select from catalog.catalog_versions)
			or exists(select from catalog.collection_items) or exists(select from catalog.rag_outbox),
			exists(select from catalog.catalog_versions where release_id=2 and is_current and note=$1)`, seedPending).Scan(&populated, &resume); err != nil {
			return err
		}
		if populated {
			return nil
		}
		if err := importSeed(ctx, tx); err != nil {
			return err
		}
		// InitGraph deliberately refuses a pre-existing homepilot database.
		if err := catalog.InitGraph(ctx); err != nil {
			return fmt.Errorf("初始化 Neo4j: %w", err)
		}
		resume = true
		return nil
	})
	if err != nil || !resume {
		return err
	}
	if _, err := catalog.Sync(ctx, db, 2); err != nil {
		return fmt.Errorf("同步 V2 图谱: %w", err)
	}
	for _, release := range []int64{2, 0} {
		products, versions, err := readVersionDataset(ctx, db, nil, release)
		if err != nil {
			return err
		}
		input, err := json.Marshal(map[string]any{"release": release, "products": products, "versions": versions})
		if err != nil {
			return err
		}
		result, status := callRAG(ctx, ragBuildHTTP, "/index", input)
		if status != http.StatusOK || !validSeedIndex(result, release) {
			return fmt.Errorf("构建索引失败，版本 %d，HTTP %d", release, status)
		}
	}
	_, err = db.Exec(ctx, "update catalog.catalog_versions set note='HomePilot 示例目录' where release_id=2 and note=$1", seedPending)
	if err == nil {
		slog.Info("V2 初始化完成，已同步图谱和检索索引", "products", 101)
	}
	return err
}

func validSeedIndex(result map[string]json.RawMessage, release int64) bool {
	var count, version int64
	return json.Unmarshal(result["count"], &count) == nil && count == 101 &&
		(release == 0 || json.Unmarshal(result["release"], &version) == nil && version == release)
}

func importSeed(ctx context.Context, tx pgx.Tx) error {
	for _, t := range []struct {
		name, columns string
		rows          int64
	}{
		{"catalog_versions", "(release_id,published_at,is_current)", 1},
		{"collection_items", "(batch_id,item_key,item_kind,payload,source_url,captured_at,review_status,content_hash)", 2734},
		{"evidence", "(release_id,evidence_id,batch_id,item_key,source_kind,url,locator,captured_at,usage_scope)", 2675},
		{"devices", "", 101},
		{"device_identifiers", "", 54},
		{"device_capabilities", "", 2517},
		{"device_prices", "", 104},
	} {
		data, err := os.ReadFile("db/seed/" + t.name + ".tsv")
		if err != nil {
			return err
		}
		tag, err := tx.Conn().PgConn().CopyFrom(ctx, bytes.NewReader(data), "COPY catalog."+t.name+t.columns+" FROM STDIN")
		if err != nil {
			return fmt.Errorf("导入 %s: %w", t.name, err)
		}
		if tag.RowsAffected() != t.rows {
			return fmt.Errorf("初始化包记录数量异常: %s", t.name)
		}
	}
	tag, err := tx.Exec(ctx, "update catalog.catalog_versions set note=$1 where release_id=2 and is_current and graph_status='pending'", seedPending)
	if err != nil {
		return err
	}
	if tag.RowsAffected() != 1 {
		return errors.New("缺少 V2 初始化版本")
	}
	_, err = tx.Exec(ctx, "select setval(pg_get_serial_sequence('catalog.catalog_versions','release_id'),2,true)")
	return err
}
