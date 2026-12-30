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
	associations                        int
}

type reader interface {
	Query(context.Context, string, ...any) (pgx.Rows, error)
	QueryRow(context.Context, string, ...any) pgx.Row
}

// Product approval gates publication. Active auto_model rows cover both automatic
// matches and manual selections. Pin their specification batch in the association
// evidence so an older release never follows a later change to the live mapping.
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
), valid_refs as materialized (
 select "Batch" batch_id,"Key" item_key from jsonb_to_recordset($1::jsonb) as refs("Batch" text,"Key" text)
), latest as (
 select distinct on (d.payload->>'model') d.payload->>'model' model,d.batch_id
 from catalog.collection_items d
 where d.item_kind='device' and d.review_status in ('pending','approved')
 and exists(select 1 from catalog.collection_items c where c.batch_id=d.batch_id and c.item_kind='capability')
 order by d.payload->>'model',(d.payload->>'version')::int desc,(d.payload->>'ts')::bigint desc,d.captured_at desc,d.batch_id
), associations as (
 select a.batch_id,s.batch_id spec_batch from standalone_shop p
 join catalog.collection_items a using(batch_id)
 join latest s on s.model=a.payload->>'model'
 where a.item_kind='auto_model' and a.review_status='pending'
 and exists(select 1 from valid_refs v where v.batch_id=s.batch_id)
), items as (
 select i.* from catalog.collection_items i join eligible using(batch_id)
 where item_kind in ('device','binding') and review_status='approved'
 union all
 select i.* from catalog.collection_items i join valid_refs using(batch_id,item_key)
 where i.item_kind='capability' and i.review_status in ('pending','approved')
 and i.batch_id in (select batch_id from eligible union select spec_batch from associations)
 union all
 select a.* from catalog.collection_items a join associations using(batch_id)
 where a.item_kind='auto_model' and a.review_status='pending'
 union all
 select p.* from catalog.collection_items p join standalone_shop using(batch_id)
 where p.item_kind='shop_product'
 union all
 select q.* from catalog.collection_items q
 where q.item_kind='price_quote' and q.review_status='approved' and q.payload->>'PriceFen' is not null
 and (q.batch_id in (select batch_id from standalone_shop) or q.batch_id in (select batch_id from linked_shop))
), facts as (
 select i.*,case when i.item_kind='auto_model' then a.spec_batch else i.item_key end locator
 from items i left join associations a using(batch_id)
) `

func Plan(ctx context.Context, db reader) (p Preview, err error) {
	p.technical, err = technicalRefs(ctx, db)
	if err != nil {
		return p, err
	}
	err = db.QueryRow(ctx, eligible+`, current_version as (select coalesce(max(release_id),0) id from catalog.catalog_versions where is_current),
 previous as (select batch_id,item_key,source_kind,locator from catalog.evidence where release_id=(select id from current_version)),
 retired as (
   select a.batch_id,a.locator from previous a
   join catalog.collection_items i using(batch_id,item_key)
   left join associations n using(batch_id)
   where a.source_kind='auto_model' and (i.review_status='revoked' or n.spec_batch<>a.locator)
 ), products as (
   select batch_id,payload->>'Name' as name,lower(payload->>'Brand') as brand,payload->>'SKU' as sku
   from facts where item_kind in ('binding','shop_product')
 ), specifications as (
   select d.batch_id,d.item_key from catalog.collection_items d
   where d.item_kind='device' and d.batch_id in (select batch_id from eligible union select spec_batch from associations)
 ), conflicts as (
   select 'sku' as kind,sku as value,batch_id,name from (
     select *,count(*) over(partition by brand,lower(sku)) as copies from products where sku<>''
   ) s where copies>1
   union all
   select 'device',d.item_key,coalesce(a.batch_id,d.batch_id),p.name from (
     select batch_id,item_key,count(*) over(partition by item_key) as copies from specifications
   ) d left join associations a on a.spec_batch=d.batch_id
   left join products p on p.batch_id=coalesce(a.batch_id,d.batch_id) where d.copies>1
   union all
   select 'missing',m.item_key,m.batch_id,p.name from (
     select batch_id,item_key from previous p
     where not (source_kind='auto_model' and batch_id in (select batch_id from retired))
     and not (source_kind='capability'
       and p.batch_id in (select locator from retired)
       and not exists(select 1 from previous d where d.source_kind='device' and d.batch_id=p.batch_id)
       and not exists(select 1 from associations a where a.spec_batch=p.batch_id))
     except select batch_id,item_key from facts
   ) m left join products p using(batch_id)
 )
 select (select id from current_version),
 count(*) filter(where item_kind in ('device','shop_product')),
 count(*) filter(where item_kind='device'),
 count(*) filter(where item_kind='shop_product'),
 count(*) filter(where item_kind='price_quote'),
 count(*) filter(where item_kind='auto_model'),
 count(*) filter(where item_kind='capability'),
 (select count(*) from catalog.collection_items where item_kind='device' and review_status='approved')-count(*) filter(where item_kind='device'),
 encode(sha256(convert_to(coalesce(string_agg(to_jsonb(f)::text,'|' order by batch_id,item_key),'') || '/' || (select id from current_version),'UTF8')),'hex'),
 exists(select batch_id,item_key,locator from facts except select batch_id,item_key,locator from previous)
 or exists(select 1 from retired),
 (select coalesce(json_agg(json_build_object('Kind',kind,'Value',value,'Batch',batch_id,'Name',name)
   order by kind,lower(value),batch_id),'[]') from conflicts)
 from facts f`, p.technical).Scan(&p.Parent, &p.Devices, &p.miotDevices, &p.shopDevices, &p.priceRows, &p.associations, &p.Capabilities, &p.Waiting, &p.Token, &p.Changed, &p.Conflicts)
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
   select $2,batch_id||'/'||item_key,batch_id,item_key,item_kind,source_url,locator,captured_at,'CN' from facts`, p.technical, id)
		if err != nil {
			return err
		}
		if tag.RowsAffected() != int64(2*p.miotDevices+p.shopDevices+p.Capabilities+p.priceRows+p.associations) {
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
   select $1,p.batch_id,coalesce(d.payload->>'model','mi-shop:'||coalesce(p.payload->'Quote'->>'productId',p.batch_id)),
   coalesce(nullif(p.payload->>'SKU',''),'goods-'||coalesce(p.payload->'Quote'->>'goodsId',p.batch_id)),
   p.payload->>'Brand',p.payload->>'Name',coalesce(nullif(p.payload->'Quote'->>'category',''),'other'),'CN',nullif(p.payload->>'SKU',''),e.evidence_id
   from catalog.evidence e join catalog.collection_items p using(batch_id,item_key)
   left join catalog.evidence a on a.release_id=e.release_id and a.batch_id=e.batch_id and a.source_kind='auto_model'
   left join catalog.collection_items d on d.batch_id=a.locator and d.item_kind='device'
   where e.release_id=$1 and e.source_kind='shop_product'`, p.shopDevices},
			{`insert into catalog.device_identifiers(release_id,binding_id,variant_id,namespace,raw_value,normalized_value,spec_urn,evidence_id)
   select $1,e.batch_id,e.batch_id,'miot',d.payload->>'model',lower(d.payload->>'model'),d.item_key,e.evidence_id
   from catalog.evidence e join catalog.collection_items d on d.item_kind='device'
    and d.batch_id=case when e.source_kind='auto_model' then e.locator else e.batch_id end
   where e.release_id=$1 and e.source_kind in ('device','auto_model')`, p.miotDevices + p.associations},
			{`insert into catalog.device_capabilities(release_id,spec_urn,siid,member_kind,iid,service_code,member_code,access,value_format,parameters,evidence_id)
   select $1,split_part(c.item_key,'/',1),(c.payload->>'siid')::int,c.payload->>'memberKind',(c.payload->>'iid')::int,
   split_part(c.payload->>'service',':',4),split_part(c.payload->>'type',':',4),
   array(select jsonb_array_elements_text(c.payload->'access')),c.payload->>'format',c.payload,e.evidence_id
   from catalog.evidence e join catalog.collection_items c using(batch_id,item_key)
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
