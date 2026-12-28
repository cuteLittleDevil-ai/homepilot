package main

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"path/filepath"

	"github.com/cuteLittleDevil-ai/homepilot/internal/catalog"
	"github.com/cuteLittleDevil-ai/homepilot/internal/mishop"
)

func main() {
	dir := flag.String("dir", mishop.DefaultDir, "mi-shop snapshot directory")
	flag.Parse()
	raw, err := os.ReadFile(filepath.Join(*dir, "snapshot.json"))
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	var snap mishop.Snapshot
	if err := json.Unmarshal(raw, &snap); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	ctx := context.Background()
	db, err := catalog.Open(ctx)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	defer db.Close()
	report, err := catalog.SyncShopPrices(ctx, db, snap.Items)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	fmt.Printf("total=%d new_products=%d price_updated=%d unchanged=%d pending_anomaly=%d\n",
		report.Total, report.NewProducts, report.PriceUpdated, report.Unchanged, report.PendingAnomaly)
}
