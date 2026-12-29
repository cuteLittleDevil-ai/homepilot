package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"time"

	"github.com/cuteLittleDevil-ai/homepilot/internal/catalog"
)

// Historical exports use their own product manifest. The live catalog may have
// changed since the graph was built and must not supply evidence for it.
func readLightExport(dir string) (lightView, error) {
	raw, err := os.ReadFile(filepath.Join(dir, "versions.json"))
	if err != nil {
		return lightView{}, err
	}
	var versions map[string]string
	if json.Unmarshal(raw, &versions) != nil || len(versions) == 0 {
		return lightView{}, errors.New("invalid LightRAG manifest")
	}
	raw, err = os.ReadFile(filepath.Join(dir, "kv_store_doc_status.json"))
	if err != nil {
		return lightView{}, err
	}
	var docs map[string]struct{ Status string }
	if json.Unmarshal(raw, &docs) != nil || len(docs) != len(versions) {
		return lightView{}, errors.New("incomplete LightRAG documents")
	}
	products := make([]ragProduct, 0, len(versions))
	for id, version := range versions {
		if id == "" || version == "" || docs[id].Status != "processed" {
			return lightView{}, errors.New("unprocessed LightRAG product")
		}
		products = append(products, ragProduct{ID: id})
	}
	return readLightView(dir, products)
}

var lightPublished = make(chan struct{}, 1)

func watchLightExports(ctx context.Context) {
	synced := map[string]time.Time{}
	ticker := time.NewTicker(time.Minute)
	defer ticker.Stop()
	for {
		syncLightExports(ctx, ".rag/light", synced, catalog.SyncLight)
		select {
		case <-ctx.Done():
			return
		case <-lightPublished:
		case <-ticker.C:
		}
	}
}

type lightWriter func(context.Context, string, string, time.Time, []map[string]any, []map[string]any) error

func syncLightExports(ctx context.Context, root string, synced map[string]time.Time, write lightWriter) {
	dirs, err := os.ReadDir(root)
	if err != nil {
		if !os.IsNotExist(err) {
			slog.Warn("LightRAG 同步无法读取本地目录")
		}
		return
	}
	for _, dir := range dirs {
		if ctx.Err() != nil {
			return
		}
		snapshot := dir.Name()
		if !dir.IsDir() || !lightSnapshot.MatchString(snapshot) {
			continue
		}
		job := lightState()
		if job.Running && !job.Trial && job.Snapshot == snapshot {
			continue
		}
		path := filepath.Join(root, snapshot)
		manifest := filepath.Join(path, "versions.json")
		info, err := os.Stat(manifest)
		if err != nil || synced[snapshot].Equal(info.ModTime()) {
			continue
		}
		view, err := readLightExport(path)
		if err != nil {
			slog.Warn("LightRAG 快照未通过同步校验", "snapshot", snapshot[:10], "errorType", fmt.Sprintf("%T", err))
			continue
		}
		// The manifest is the final write of a successful full build.
		latest, err := os.Stat(manifest)
		if err != nil || !os.SameFile(info, latest) || !info.ModTime().Equal(latest.ModTime()) {
			continue
		}
		// A failed in-place rebuild can leave a new GraphML beside an old manifest.
		graph, err := os.Stat(filepath.Join(path, "graph_chunk_entity_relation.graphml"))
		if err != nil || graph.ModTime().After(info.ModTime()) {
			continue
		}
		revision := fmt.Sprintf("%s-%x", snapshot, view.digest)
		nodes := make([]map[string]any, 0, len(view.Nodes))
		for _, n := range view.Nodes {
			nodes = append(nodes, map[string]any{"name": n.ID, "kind": n.Kind, "description": n.Description, "chunks": n.Chunks})
		}
		edges := make([]map[string]any, 0, len(view.Edges))
		for _, e := range view.Edges {
			edges = append(edges, map[string]any{"source": e.Source, "target": e.Target, "kind": e.Kind, "description": e.Description, "weight": e.Weight, "chunks": e.Chunks})
		}
		run, cancel := context.WithTimeout(ctx, 2*time.Minute)
		err = write(run, snapshot, revision, info.ModTime(), nodes, edges)
		cancel()
		if err != nil {
			slog.Warn("LightRAG 同步至 homepilot-light 失败，将自动重试", "snapshot", snapshot[:10], "errorType", fmt.Sprintf("%T", err))
			continue
		}
		synced[snapshot] = info.ModTime()
		slog.Info("LightRAG 已同步至 homepilot-light", "snapshot", snapshot[:10], "nodes", len(nodes), "edges", len(edges))
	}
}
