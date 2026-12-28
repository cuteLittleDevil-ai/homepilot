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
	initialize := flag.Bool("init", false, "create the homepilot database and initialize its graph type")
	version := flag.Int64("version", 0, "published release ID (default current)")
	flag.Parse()
	if *version < 0 || flag.NArg() != 0 || (*initialize && flag.NFlag() != 1) {
		slog.Error("usage: graph-builder [-init | -version ID]")
		os.Exit(1)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
	defer cancel()
	if *initialize {
		if err := catalog.InitGraph(ctx); err != nil {
			slog.Error("graph-builder failed", "error", err)
			os.Exit(1)
		}
		fmt.Println("homepilot graph type and indexes initialized")
		return
	}
	db, err := catalog.Open(ctx)
	if err != nil {
		slog.Error("graph-builder failed", "error", err)
		os.Exit(1)
	}
	defer db.Close()
	if *version == 0 {
		if err = db.QueryRow(ctx, "select release_id from catalog.catalog_versions where is_current").Scan(version); err != nil {
			slog.Error("graph-builder failed", "error", err)
			os.Exit(1)
		}
	}
	counts, err := catalog.Sync(ctx, db, *version)
	if err != nil {
		slog.Error("graph-builder failed", "error", err)
		os.Exit(1)
	}
	fmt.Printf("version=%d %+v\n", *version, counts)
}
