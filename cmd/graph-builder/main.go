package main

import (
	"context"
	"flag"
	"fmt"
	"github.com/cuteLittleDevil-ai/homepilot/internal/catalog"
	"log"
	"time"
)

func main() {
	version := flag.Int64("version", 0, "published release ID (default current)")
	flag.Parse()
	if *version < 0 || flag.NArg() != 0 {
		log.Fatal("usage: graph-builder [-version ID]")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
	defer cancel()
	db, err := catalog.Open(ctx)
	if err != nil {
		log.Fatal(err)
	}
	defer db.Close()
	if *version == 0 {
		if err = db.QueryRow(ctx, "select release_id from catalog.catalog_versions where is_current").Scan(version); err != nil {
			log.Fatal(err)
		}
	}
	counts, err := catalog.Sync(ctx, db, *version)
	if err != nil {
		log.Fatal(err)
	}
	fmt.Printf("version=%d %+v\n", *version, counts)
}
