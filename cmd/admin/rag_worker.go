package main

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"net/http"
	"time"

	"github.com/jackc/pgx/v5"
)

// Serialize snapshot publication across admin instances without locking source rows.
func lockIndex(ctx context.Context, tx pgx.Tx) (bool, error) {
	var locked bool
	err := tx.QueryRow(ctx, "select pg_try_advisory_xact_lock(72199031)").Scan(&locked)
	return locked, err
}

func (s server) watchRAG(ctx context.Context) {
	var installed bool
	if err := s.db.QueryRow(ctx, "select to_regclass('catalog.rag_outbox') is not null").Scan(&installed); err != nil || !installed {
		slog.Warn("检索自动同步未启动，请检查数据库及 002_rag_outbox.sql")
		return
	}
	ticker := time.NewTicker(3 * time.Second)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			run, cancel := context.WithTimeout(ctx, 60*time.Second)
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
	if err := processRAG(ctx, tx, ragHTTP); err != nil {
		return err
	}
	return tx.Commit(ctx)
}

func processRAG(ctx context.Context, tx pgx.Tx, client *http.Client) error {
	var ids []string
	var revisions []int64
	err := tx.QueryRow(ctx, `select array_agg(batch_id order by batch_id),array_agg(revision order by batch_id)
 from (select batch_id,revision from catalog.rag_outbox
 where processed_at is null and retry_at<=now() order by retry_at,queued_at limit 100) pending`).Scan(&ids, &revisions)
	if err != nil || len(ids) == 0 {
		return err
	}
	start := time.Now()
	var products, versions json.RawMessage
	if err = tx.QueryRow(ctx, ragDataset, ids, true).Scan(&products, &versions); err != nil {
		return err
	}
	input, err := json.Marshal(map[string]any{"batches": ids, "products": products, "versions": versions})
	if err != nil {
		return err
	}
	_, status := callRAG(ctx, client, "/sync", input)
	duration := time.Since(start).Milliseconds()
	if _, err = tx.Exec(ctx, finishRAG, ids, revisions, status, duration); err != nil {
		return err
	}
	if status != http.StatusOK {
		slog.Warn("检索增量同步待重试", "status", status, "batches", len(ids))
	}
	return nil
}
