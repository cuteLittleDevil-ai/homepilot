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
	dir := flag.String("dir", ".collector/miot", "collector output directory")
	flag.Parse()
	if flag.NArg() != 0 {
		log.Fatal("unexpected arguments")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	rows, err := catalog.ReadSnapshot(*dir)
	if err != nil {
		log.Fatal(err)
	}
	db, err := catalog.Open(ctx)
	if err != nil {
		log.Fatal(err)
	}
	defer db.Close()
	n, err := catalog.Import(ctx, db, rows)
	if err != nil {
		log.Fatal(err)
	}
	fmt.Printf("validated=%d added=%d unchanged=%d\n", len(rows), n, int64(len(rows))-n)
}
