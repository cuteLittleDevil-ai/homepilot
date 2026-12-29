package catalog

import (
	"context"
	"errors"
	"strings"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

type PublishConflict struct {
	Kind, Value, Batch, Name string
}

type Preview struct {
	Parent                              int64
	Devices, Capabilities, Waiting      int
	Token                               string
	Changed, Conflict                   bool
	Conflicts                           []PublishConflict
	technical                           []Ref
	miotDevices, shopDevices, priceRows int
}

type reader interface {
	Query(context.Context, string, ...any) (pgx.Rows, error)
	QueryRow(context.Context, string, ...any) pgx.Row
}

// Human review covers the product binding or standalone shop admission.
// Imported declarations are technical evidence only. Preserve explicit historical exclusions without blocking a product.
const eligible = `with eligible as (
 select batch_id from catalog.collection_items where item_kind in ('device','binding')
 group by batch_id having count(*) filter(where item_kind='device' and review_status='approved')=1
 and count(*) filter(where item_kind='binding' and review_status='approved' and payload->>'Confirmed'='true')=1
 and not bool_or(review_status='pending')
), standalone_shop as (
 select p.batch_id from catalog.collection_items p
 where p.item_kind='shop_product' and p.review_status='approved' and p.payload->>'Confirmed'='true'
 and not exists(select 1 from catalog.collection_items l where l.batch_id=p.batch_id and l.item_kind='shop_link' and l.review_status='approved')
), linked_shop as (
 select l.batch_id from catalog.collection_items l
 where l.item_kind='shop_link' and l.review_status='approved'
 and l.payload->>'Batch' in (select batch_id from eligible)
), facts as (
 select i.* from catalog.collection_items i join eligible using(batch_id)
 where (item_kind in ('device','binding') and review_status='approved')
 or (item_kind='capability' and review_status in ('pending','approved') and (batch_id,item_key) in
 (select "Batch","Key" from jsonb_to_recordset($1::jsonb) as refs("Batch" text,"Key" text)))
 union all
 select p.* from catalog.collection_items p join standalone_shop using(batch_id)
 where p.item_kind='shop_product'
 union all
 select q.* from catalog.collection_items q
 where q.item_kind='price_quote' and q.review_status='approved' and q.payload->>'PriceFen' is not null
 and (q.batch_id in (select batch_id from standalone_shop) or q.batch_id in (select batch_id from linked_shop))
) `

func Plan(ctx context.Context, db reader) (p Preview, err error) {
	p.technical, err = technicalRefs(ctx, db)
	if err != nil {
		return p, err
	}
	err = db.QueryRow(ctx, eligible+`, current_version as (select coalesce(max(release_id),0) id from catalog.catalog_versions where is_current),
 previous as (select batch_id,item_key from catalog.evidence where release_id=(select id from current_version)),
 products as (
   select batch_id,payload->>'Name' as name,lower(payload->>'Brand') as brand,payload->>'SKU' as sku
   from facts where item_kind in ('binding','shop_product')
 ), conflicts as (
   select 'sku' as kind,sku as value,batch_id,name from (
     select *,count(*) over(partition by brand,lower(sku)) as copies from products where sku<>''
   ) s where copies>1
   union all
   select 'device',d.item_key,d.batch_id,p.name from (
     select batch_id,item_key,count(*) over(partition by item_key) as copies from facts where item_kind='device'
   ) d left join products p using(batch_id) where d.copies>1
   union all
   select 'missing',m.item_key,m.batch_id,p.name from (
     select * from previous except select batch_id,item_key from facts
   ) m left join products p using(batch_id)
 )
 select (select id from current_version),
 count(*) filter(where item_kind in ('device','shop_product')),
 count(*) filter(where item_kind='device'),
 count(*) filter(where item_kind='shop_product'),
 count(*) filter(where item_kind='price_quote'),
 count(*) filter(where item_kind='capability'),
 (select count(*) from catalog.collection_items where item_kind='device' and review_status='approved')-count(*) filter(where item_kind='device'),
 encode(sha256(convert_to(coalesce(string_agg(to_jsonb(f)::text,'|' order by batch_id,item_key),'') || '/' || (select id from current_version),'UTF8')),'hex'),
 exists(select batch_id,item_key from facts except select * from previous),
 (select coalesce(json_agg(json_build_object('Kind',kind,'Value',value,'Batch',batch_id,'Name',name)
   order by kind,lower(value),batch_id),'[]') from conflicts)
 from facts f`, p.technical).Scan(&p.Parent, &p.Devices, &p.miotDevices, &p.shopDevices, &p.priceRows, &p.Capabilities, &p.Waiting, &p.Token, &p.Changed, &p.Conflicts)
	p.Conflict = len(p.Conflicts) > 0
	return
}

var ErrPublish = errors.New("预览已变化、存在冲突或没有可发布的新增记录，请刷新后核对")

func Publish(ctx context.Context, db *pgxpool.Pool, token, note string) (int64, error) {
	if len(token) != 64 || strings.TrimSpace(note) == "" || len(note) > 900 {
		return 0, ErrPublish
	}
	var id int64
	err := pgx.BeginFunc(ctx, db, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, "lock table catalog.catalog_versions in share row exclusive mode"); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, "lock table catalog.collection_items in share mode"); err != nil {
			return err
		}
		p, err := Plan(ctx, tx)
		if err != nil {
			return err
		}
		if p.Token != token || !p.Changed || p.Conflict || p.Devices == 0 {
			return ErrPublish
		}
		err = tx.QueryRow(ctx, `insert into catalog.catalog_versions(parent_id,note) values(nullif($1::bigint,0),$2) returning release_id`, p.Parent, note).Scan(&id)
		if err != nil {
			return err
		}
		tag, err := tx.Exec(ctx, eligible+`insert into catalog.evidence(release_id,evidence_id,batch_id,item_key,source_kind,url,locator,captured_at,usage_scope)
   select $2,batch_id||'/'||item_key,batch_id,item_key,item_kind,source_url,item_key,captured_at,'CN' from facts`, p.technical, id)
		if err != nil {
			return err
		}
		if tag.RowsAffected() != int64(2*p.miotDevices+p.shopDevices+p.Capabilities+p.priceRows) {
			return ErrPublish
		}
		for _, step := range []struct {
			sql      string
			expected int
		}{
			{`insert into catalog.devices(release_id,variant_id,model_id,variant_code,brand,display_name,category,region,retail_model,evidence_id)
   select $1,d.batch_id,d.payload->>'model',b.payload->>'SKU',b.payload->>'Brand',b.payload->>'Name',split_part(d.item_key,':',4),'CN',b.payload->>'SKU',e.evidence_id
   from catalog.evidence e join catalog.collection_items b using(batch_id,item_key)
   join catalog.collection_items d on d.batch_id=b.batch_id and d.item_kind='device'
   where e.release_id=$1 and e.source_kind='binding' and b.item_key='cn/'||d.item_key`, p.miotDevices},
			{`insert into catalog.devices(release_id,variant_id,model_id,variant_code,brand,display_name,category,region,retail_model,evidence_id)
   select $1,p.batch_id,'mi-shop:'||coalesce(p.payload->'Quote'->>'productId',p.batch_id),
   coalesce(nullif(p.payload->>'SKU',''),'goods-'||coalesce(p.payload->'Quote'->>'goodsId',p.batch_id)),
   p.payload->>'Brand',p.payload->>'Name',coalesce(nullif(p.payload->'Quote'->>'category',''),'other'),'CN',nullif(p.payload->>'SKU',''),e.evidence_id
   from catalog.evidence e join catalog.collection_items p using(batch_id,item_key)
   where e.release_id=$1 and e.source_kind='shop_product'`, p.shopDevices},
			{`insert into catalog.device_identifiers(release_id,binding_id,variant_id,namespace,raw_value,normalized_value,spec_urn,evidence_id)
   select $1,batch_id,batch_id,'miot',payload->>'model',lower(payload->>'model'),item_key,evidence_id
   from catalog.evidence join catalog.collection_items using(batch_id,item_key) where release_id=$1 and source_kind='device'`, p.miotDevices},
			{`insert into catalog.device_capabilities(release_id,spec_urn,siid,member_kind,iid,service_code,member_code,access,value_format,parameters,evidence_id)
   select $1,i.spec_urn,(c.payload->>'siid')::int,c.payload->>'memberKind',(c.payload->>'iid')::int,
   split_part(c.payload->>'service',':',4),split_part(c.payload->>'type',':',4),
   array(select jsonb_array_elements_text(c.payload->'access')),c.payload->>'format',c.payload,e.evidence_id
   from catalog.evidence e join catalog.collection_items c using(batch_id,item_key)
   join catalog.device_identifiers i on i.release_id=e.release_id and i.variant_id=e.batch_id
   where e.release_id=$1 and e.source_kind='capability' and c.payload->>'kind'='DECLARES'`, p.Capabilities},
		} {
			tag, err := tx.Exec(ctx, step.sql, id)
			if err != nil {
				return err
			}
			if tag.RowsAffected() != int64(step.expected) {
				return ErrPublish
			}
		}
		if _, err = tx.Exec(ctx, `with all_prices as (
   select e.batch_id variant_id,e.batch_id||'/ref' price_id,(i.payload->>'PriceFen')::bigint amount_fen,
   case when e.source_kind='shop_product' then 'mi-shop' else 'reviewed' end channel,i.captured_at observed_at,e.evidence_id
   from catalog.evidence e join catalog.collection_items i using(batch_id,item_key)
   where e.release_id=$1 and e.source_kind in ('binding','shop_product') and i.payload->>'PriceFen' is not null
   union all
   select coalesce(l.payload->>'Batch',e.batch_id) variant_id,e.evidence_id price_id,(q.payload->>'PriceFen')::bigint amount_fen,
   'mi-shop' channel,q.captured_at observed_at,e.evidence_id
   from catalog.evidence e join catalog.collection_items q using(batch_id,item_key)
   left join catalog.collection_items l on l.batch_id=e.batch_id and l.item_kind='shop_link' and l.review_status='approved'
   where e.release_id=$1 and e.source_kind='price_quote' and q.payload->>'PriceFen' is not null
   ), ranked as (
   select *, row_number() over (partition by variant_id order by observed_at desc, price_id desc) rn from all_prices
   )
   insert into catalog.device_prices(release_id,price_id,variant_id,amount_fen,currency,channel,observed_at,is_reference,evidence_id)
   select $1,price_id,variant_id,amount_fen,'CNY',channel,observed_at,rn=1,evidence_id from ranked`, id); err != nil {
			return err
		}
		if _, err = tx.Exec(ctx, "update catalog.catalog_versions set is_current=false where is_current"); err != nil {
			return err
		}
		_, err = tx.Exec(ctx, "update catalog.catalog_versions set is_current=true where release_id=$1", id)
		return err
	})
	return id, err
}
