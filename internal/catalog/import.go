package catalog

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"time"

	"github.com/cuteLittleDevil-ai/homepilot/internal/miot"
	"github.com/jackc/pgx/v5/pgxpool"
)

const origin = "https://miot-spec.org/miot-spec-v2/"

type Item struct {
	Batch, Key, Kind, URL, Hash string
	Captured                    time.Time
	Payload                     json.RawMessage
}

func hash(raw []byte) string { return fmt.Sprintf("%x", sha256.Sum256(raw)) }

func verified(path, url string, src miot.Source) ([]byte, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	if src.URL != url || src.Captured.IsZero() || src.Captured.After(time.Now().Add(5*time.Minute)) || src.Hash != hash(raw) {
		return nil, fmt.Errorf("invalid source or checksum: %s", path)
	}
	return raw, nil
}

// Reparse cached upstream responses so an edited snapshot cannot introduce facts.
func ReadSnapshot(dir string) ([]Item, error) {
	raw, err := os.ReadFile(filepath.Join(dir, "snapshot.json"))
	if err != nil {
		return nil, err
	}
	var b miot.Batch
	if err = json.Unmarshal(raw, &b); err != nil {
		return nil, err
	}
	index, err := verified(filepath.Join(dir, "raw", "instances.json"), origin+"instances?status=all", b.Index)
	if err != nil {
		return nil, err
	}
	devices, err := miot.Catalog(index)
	if err != nil {
		return nil, err
	}
	if b.Review != "pending" || !slices.Equal(devices, b.Devices) {
		return nil, errors.New("invalid snapshot or index mismatch")
	}
	details := map[string]miot.Details{}
	for _, d := range b.Details {
		if _, ok := details[d.Type]; ok {
			return nil, errors.New("duplicate spec")
		}
		details[d.Type] = d
	}
	var rows []Item
	for _, d := range devices {
		spec, ok := details[d.Type]
		if ok {
			path := filepath.Join(dir, "raw", fmt.Sprintf("%s-%d.json", hash([]byte(d.Type)), d.Timestamp))
			data, err := verified(path, origin+"instance?type="+d.Type, spec.Source)
			if err != nil {
				return nil, err
			}
			edges, err := miot.ParseSpec(data, d.Type)
			if err != nil {
				return nil, err
			}
			expected, _ := json.Marshal(edges)
			actual, _ := json.Marshal(spec.Edges)
			if d.Model != spec.Model || !bytes.Equal(expected, actual) {
				return nil, fmt.Errorf("spec mismatch: %s", d.Type)
			}
			delete(details, d.Type)
		}
		rows = append(rows, specItems(d, b.Index, spec)...)
	}
	if len(details) != 0 {
		return nil, errors.New("unknown spec")
	}
	return rows, nil
}

func specItems(d miot.Device, index miot.Source, spec miot.Details) []Item {
	var rows []Item
	// One content-addressed batch per specification. A changed declaration
	// must never inherit an earlier decision for that specification.
	payload, _ := json.Marshal(d)
	batch := "miot-" + hash(append(slices.Clone(payload), spec.Source.Hash...))
	rows = append(rows, Item{batch, d.Type, "device", index.URL, hash(payload), index.Captured, payload})
	for _, e := range spec.Edges {
		key := fmt.Sprintf("%s/%d/%s/%d", d.Type, e.SIID, e.MemberKind, e.IID)
		data, _ := json.Marshal(e)
		rows = append(rows, Item{batch, key, "capability", spec.Source.URL, hash(data), spec.Source.Captured, data})
	}
	return rows
}

// One statement makes a replay atomic without creating staging tables.
func Import(ctx context.Context, db *pgxpool.Pool, rows []Item) (int64, error) {
	raw, err := json.Marshal(rows)
	if err != nil {
		return 0, err
	}
	tag, err := db.Exec(ctx, `INSERT INTO catalog.collection_items
 (batch_id,item_key,item_kind,payload,source_url,captured_at,content_hash)
 SELECT "Batch","Key","Kind","Payload","URL","Captured","Hash"
 FROM jsonb_to_recordset($1::jsonb) AS r("Batch" text,"Key" text,"Kind" text,"Payload" jsonb,"URL" text,"Captured" timestamptz,"Hash" text)
 ON CONFLICT (batch_id,item_key) DO NOTHING`, raw)
	return tag.RowsAffected(), err
}
