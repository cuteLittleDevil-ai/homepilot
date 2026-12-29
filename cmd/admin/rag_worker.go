package main

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"maps"
	"net/http"
	"time"

	"github.com/cuteLittleDevil-ai/homepilot/internal/catalog"
	"github.com/jackc/pgx/v5"
)

// Serialize snapshot publication across admin instances without locking source rows.
func lockIndex(ctx context.Context, tx pgx.Tx) (bool, error) {
	var locked bool
	err := tx.QueryRow(ctx, "select pg_try_advisory_xact_lock(72199031)").Scan(&locked)
	return locked, err
}

func (s server) watchSpecs(ctx context.Context) {
	for {
		if err := catalog.BackfillSpecs(ctx, s.db); err != nil {
			slog.Warn("MIoT 规格补采暂不可用", "errorType", fmt.Sprintf("%T", err))
		}
		select {
		case <-ctx.Done():
			return
		case <-time.After(5 * time.Minute):
		}
	}
}

func (s server) watchRAG(ctx context.Context) {
	ticker := time.NewTicker(3 * time.Second)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			run, cancel := context.WithTimeout(ctx, ragBuildTimeout+5*time.Second)
			err := s.syncRAG(run)
			cancel()
			if err != nil {
				slog.Warn("检索同步失败，保留待处理批次", "errorType", fmt.Sprintf("%T", err))
			}
		}
	}
}

const finishRAG = `update catalog.rag_outbox q set
 processed_at=case when $3=200 then clock_timestamp() end,
 attempts=attempts+1, last_status=$3,duration_ms=$4,
 retry_at=clock_timestamp()+make_interval(secs=>least(300,3*(1<<least(attempts,7))))
 from unnest($1::text[],$2::bigint[]) as job(id,rev)
 where q.batch_id=job.id and q.revision=job.rev`

func (s server) syncRAG(ctx context.Context) error {
	tx, err := s.db.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(context.Background())
	if locked, err := lockIndex(ctx, tx); err != nil || !locked {
		return err
	}
	if err := processRAG(ctx, tx, ragBuildHTTP, catalog.BuildRAGGraph); err != nil {
		return err
	}
	return tx.Commit(ctx)
}

type previewBuilder func(context.Context, int64, string, json.RawMessage, json.RawMessage) error

func processRAG(ctx context.Context, tx pgx.Tx, client *http.Client, build previewBuilder) error {
	var ids []string
	var revisions []int64
	err := tx.QueryRow(ctx, `select array_agg(batch_id order by batch_id),array_agg(revision order by batch_id)
 from (select batch_id,revision from catalog.rag_outbox
 where processed_at is null and retry_at<=now() order by retry_at,queued_at limit 100) pending`).Scan(&ids, &revisions)
	if err != nil || len(ids) == 0 {
		return err
	}
	// Device batches and shop batches have separate IDs. Queue dependent
	// products for the next bounded /sync call, including capability revocations.
	if _, err := tx.Exec(ctx, `insert into catalog.rag_outbox as q(batch_id)
 select distinct a.batch_id from catalog.collection_items d
 join catalog.collection_items a on a.item_kind='auto_model' and a.review_status='pending'
 and a.payload->>'model'=d.payload->>'model'
 where d.batch_id=any($1::text[]) and d.item_kind='device' and not (a.batch_id=any($1::text[]))
 order by a.batch_id
 on conflict(batch_id) do update set revision=q.revision+1,queued_at=now(),processed_at=null,
 attempts=0,retry_at=now(),last_status=null,duration_ms=null where q.processed_at is not null`, ids); err != nil {
		return err
	}
	start := time.Now()
	products, versions, err := readDataset(ctx, tx, ids)
	if err != nil {
		return err
	}
	input, err := json.Marshal(map[string]any{"batches": ids, "products": products, "versions": versions})
	if err != nil {
		return err
	}
	result, status := callRAG(ctx, client, "/sync", input)
	if status == http.StatusOK {
		// Only the last batch can build a complete graph. Leave newer revisions
		// pending via finishRAG's revision guard.
		var more bool
		if err := tx.QueryRow(ctx, `select exists(select 1 from catalog.rag_outbox
   where processed_at is null and not (batch_id = any($1::text[])))`, ids).Scan(&more); err != nil {
			return err
		}
		if !more {
			all, hashes, err := readDataset(ctx, tx, nil)
			if err != nil {
				status = http.StatusInternalServerError
			} else {
				status = syncPreview(ctx, result, all, hashes, build)
			}
		}
	}
	duration := time.Since(start).Milliseconds()
	if _, err = tx.Exec(ctx, finishRAG, ids, revisions, status, duration); err != nil {
		return err
	}
	if status != http.StatusOK {
		slog.Warn("检索增量同步待重试", "status", status, "batches", len(ids))
	}
	return nil
}

func syncPreview(ctx context.Context, result map[string]json.RawMessage, products, hashes json.RawMessage, build previewBuilder) int {
	var snapshot string
	var indexed, current map[string]string
	if json.Unmarshal(result["snapshot"], &snapshot) != nil || json.Unmarshal(result["versions"], &indexed) != nil || indexed == nil {
		return http.StatusBadGateway
	}
	version, err := catalog.PreviewVersion(snapshot)
	if err != nil {
		return http.StatusBadGateway
	}
	// A concurrent review can change the full dataset after /sync returns.
	if json.Unmarshal(hashes, &current) != nil || current == nil || !maps.Equal(indexed, current) {
		return http.StatusConflict
	}
	if len(current) > 0 {
		if err := build(ctx, version, snapshot, products, hashes); err != nil {
			slog.Warn("KG-RAG 预览图同步失败", "errorType", fmt.Sprintf("%T", err))
			return http.StatusServiceUnavailable
		}
	}
	return http.StatusOK
}
