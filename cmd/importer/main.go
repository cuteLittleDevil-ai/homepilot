package main

import (
	"context"
	"flag"
	"fmt"
	"log/slog"
	"os"
	"time"

	"github.com/cuteLittleDevil-ai/homepilot/internal/catalog"
)

func main() {
	dir := flag.String("dir", ".collector/miot", "collector output directory")
	flag.Parse()
	if flag.NArg() != 0 {
		slog.Error("unexpected arguments")
		os.Exit(1)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	rows, err := catalog.ReadSnapshot(*dir)
	if err != nil {
		slog.Error("importer failed", "error", err)
		os.Exit(1)
	}
	db, err := catalog.Open(ctx)
	if err != nil {
		slog.Error("importer failed", "error", err)
		os.Exit(1)
	}
	defer db.Close()
	n, err := catalog.Import(ctx, db, rows)
	if err != nil {
		slog.Error("importer failed", "error", err)
		os.Exit(1)
	}
	fmt.Printf("validated=%d added=%d unchanged=%d\n", len(rows), n, int64(len(rows))-n)
}
