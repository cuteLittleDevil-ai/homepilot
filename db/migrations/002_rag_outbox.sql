BEGIN;

-- One pending notification per batch. A new revision supersedes any in-flight work.
CREATE TABLE catalog.rag_outbox (
 batch_id text PRIMARY KEY,
 revision bigint NOT NULL DEFAULT 1,
 queued_at timestamptz NOT NULL DEFAULT clock_timestamp(),
 processed_at timestamptz,
 attempts integer NOT NULL DEFAULT 0,
 retry_at timestamptz NOT NULL DEFAULT now(),
 last_status integer,
 duration_ms integer
);
CREATE INDEX rag_pending ON catalog.rag_outbox(retry_at, queued_at) WHERE processed_at IS NULL;

CREATE FUNCTION catalog.enqueue_rag() RETURNS trigger LANGUAGE plpgsql AS $$
DECLARE
 old_batch text;
 new_batch text;
BEGIN
 IF TG_OP <> 'INSERT' AND OLD.item_kind IN ('binding','device','capability','shop_product','shop_link') THEN
   old_batch := OLD.batch_id;
 END IF;
 IF TG_OP <> 'DELETE' AND NEW.item_kind IN ('binding','device','capability','shop_product','shop_link') THEN
   new_batch := NEW.batch_id;
 END IF;
 IF TG_OP = 'UPDATE' AND
    (OLD.batch_id, OLD.item_key, OLD.item_kind, OLD.review_status, OLD.source_url, OLD.payload)
    IS NOT DISTINCT FROM
    (NEW.batch_id, NEW.item_key, NEW.item_kind, NEW.review_status, NEW.source_url, NEW.payload) THEN
    RETURN NULL;
 END IF;
 INSERT INTO catalog.rag_outbox AS q(batch_id)
 SELECT DISTINCT id FROM unnest(ARRAY[old_batch,new_batch]) AS u(id) WHERE id IS NOT NULL ORDER BY id
 ON CONFLICT(batch_id) DO UPDATE SET revision=q.revision+1, queued_at=clock_timestamp(),
   processed_at=NULL, attempts=0, retry_at=now(), last_status=NULL, duration_ms=NULL;
 RETURN NULL;
END $$;

CREATE TRIGGER rag_changed AFTER INSERT OR UPDATE OR DELETE ON catalog.collection_items
FOR EACH ROW EXECUTE FUNCTION catalog.enqueue_rag();

COMMIT;
