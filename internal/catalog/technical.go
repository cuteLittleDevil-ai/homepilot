package catalog

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"strings"

	"github.com/cuteLittleDevil-ai/homepilot/internal/miot"
)

type declaration struct {
	Ref
	Source, Digest, DeviceSource, DeviceDigest, Status string
	Data, Device                                       json.RawMessage
}

// Check the canonical payloads hashed by ReadSnapshot, not PostgreSQL's JSONB text.
func matches(raw []byte, value any, digest string) bool {
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.DisallowUnknownFields()
	if dec.Decode(value) != nil {
		return false
	}
	data, err := json.Marshal(value)
	return err == nil && hash(data) == digest
}

func (r declaration) hint() string {
	var d miot.Device
	var e miot.Edge
	deviceOK := matches(r.Device, &d, r.DeviceDigest)
	edgeOK := matches(r.Data, &e, r.Digest)
	var hint string
	switch {
	case r.Status != "pending" && r.Status != "approved":
		hint = "缺少对应规格或规格已拒绝、撤销"
	case !deviceOK || !edgeOK:
		hint = "内容与导入摘要不符"
	case !strings.HasPrefix(r.Batch, "miot-") || r.DeviceSource != origin+"instances?status=all" || r.Source != origin+"instance?type="+d.Type:
		hint = "来源与 MIoT 规格不符"
	case d.Status != "released" || d.Version <= 0 || d.Timestamp <= 0 || strings.TrimSpace(d.Model) == "" || !miot.ValidType(d.Type, "device"):
		hint = "规格信息不完整"
	case e.Kind != "DECLARES" || e.SIID <= 0 || e.IID <= 0 || !slices.Contains([]string{"property", "action", "event"}, e.MemberKind) ||
		!miot.ValidType(e.Service, "service") || !miot.ValidType(e.Type, e.MemberKind) ||
		r.Key != fmt.Sprintf("%s/%d/%s/%d", d.Type, e.SIID, e.MemberKind, e.IID):
		hint = "接口标识与规格不符"
	case e.MemberKind == "property":
		if !slices.Contains([]string{"bool", "float", "string", "uint8", "uint16", "uint32", "int8", "int16", "int32"}, e.Format) {
			hint = "属性格式缺失或未知"
		} else if len(e.Access) == 0 {
			hint = "属性未声明读写或通知权限"
		} else {
			for i, a := range e.Access {
				if (a != "read" && a != "write" && a != "notify") || slices.Contains(e.Access[:i], a) {
					hint = "属性权限未知或重复"
					break
				}
			}
		}
	case len(e.Access) != 0 || e.Format != "":
		hint = "动作或事件含异常属性字段"
	}
	return hint
}

// Technical warnings never create review tasks. Only declarations with intact
// provenance and identifiers can be included in a published snapshot.
func TechnicalHints(ctx context.Context, db reader, batch string) (map[string]string, error) {
	hints := map[string]string{}
	err := declarations(ctx, db, batch, func(r declaration) {
		if reason := r.hint(); reason != "" {
			hints[r.Key] = reason
		}
	})
	return hints, err
}

func technicalRefs(ctx context.Context, db reader) ([]Ref, error) {
	refs := []Ref{}
	err := declarations(ctx, db, "", func(r declaration) {
		if r.hint() == "" {
			refs = append(refs, r.Ref)
		}
	})
	return refs, err
}

func declarations(ctx context.Context, db reader, batch string, visit func(declaration)) error {
	rows, err := db.Query(ctx, `select c.batch_id,c.item_key,c.source_url,c.content_hash,c.payload,
 d.source_url,d.content_hash,d.review_status,d.payload
 from catalog.collection_items c join catalog.collection_items d using(batch_id)
 where c.item_kind='capability' and c.review_status in ('pending','approved')
 and d.item_kind='device' and (($1='' and d.review_status in ('approved','pending')) or c.batch_id=$1)
 and d.item_key=split_part(c.item_key,'/',1)`, batch)
	if err != nil {
		return err
	}
	defer rows.Close()

	for rows.Next() {
		var r declaration
		if err := rows.Scan(&r.Batch, &r.Key, &r.Source, &r.Digest, &r.Data, &r.DeviceSource, &r.DeviceDigest, &r.Status, &r.Device); err != nil {
			return err
		}
		visit(r)
	}
	return rows.Err()
}
