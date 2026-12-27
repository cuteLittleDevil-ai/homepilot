package main

import (
	"context"
	"flag"
	"fmt"
	"log"
	"time"

	"github.com/cuteLittleDevil-ai/homepilot/internal/catalog"
)

func main() {
	initialize := flag.Bool("init", false, "create the homepilot database and initialize its graph type")
	version := flag.Int64("version", 0, "published release ID (default current)")
	flag.Parse()
	if *version < 0 || flag.NArg() != 0 || (*initialize && flag.NFlag() != 1) {
		log.Fatal("usage: graph-builder [-init | -version ID]")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
	defer cancel()
	if *initialize {
		if err := catalog.InitGraph(ctx); err != nil {
			log.Fatal(err)
		}
		fmt.Println("homepilot graph type and indexes initialized")
		return
	}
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
