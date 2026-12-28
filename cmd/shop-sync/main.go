package main

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"

	"github.com/cuteLittleDevil-ai/homepilot/internal/catalog"
	"github.com/cuteLittleDevil-ai/homepilot/internal/mishop"
)

func main() {
	dir := flag.String("dir", mishop.DefaultDir, "mi-shop snapshot directory")
	modelsOnly := flag.Bool("models-only", false, "match models without updating prices")
	flag.Parse()
	raw, err := os.ReadFile(filepath.Join(*dir, "snapshot.json"))
	if err != nil {
		slog.Error("shop-sync failed", "error", err)
		os.Exit(1)
	}
	var snap mishop.Snapshot
	if err := json.Unmarshal(raw, &snap); err != nil {
		slog.Error("shop-sync failed", "error", err)
		os.Exit(1)
	}
	ctx := context.Background()
	db, err := catalog.Open(ctx)
	if err != nil {
		slog.Error("shop-sync failed", "error", err)
		os.Exit(1)
	}
	defer db.Close()
	if *modelsOnly {
		n, err := catalog.SyncModels(ctx, db, snap.Items)
		if err != nil {
			slog.Error("自动关联失败", "error", err)
			os.Exit(1)
		}
		fmt.Printf("auto_models=%d\n", n)
		return
	}
	report, err := catalog.SyncCollection(ctx, db, *dir, snap.Items)
	if err != nil {
		slog.Error("shop-sync failed", "error", err)
		os.Exit(1)
	}
	fmt.Printf("total=%d new_products=%d price_updated=%d unchanged=%d pending_anomaly=%d\n",
		report.Total, report.NewProducts, report.PriceUpdated, report.Unchanged, report.PendingAnomaly)
}
