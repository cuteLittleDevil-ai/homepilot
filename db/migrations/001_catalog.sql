BEGIN;
CREATE SCHEMA IF NOT EXISTS catalog;
CREATE TABLE catalog.collection_items (
 batch_id text NOT NULL, item_key text NOT NULL, item_kind text NOT NULL,
 payload jsonb NOT NULL, source_url text NOT NULL, captured_at timestamptz NOT NULL,
 review_status text NOT NULL DEFAULT 'pending' CHECK (review_status IN ('pending','approved','rejected','revoked')),
 reviewed_at timestamptz, review_note text, content_hash text NOT NULL,
 PRIMARY KEY(batch_id,item_key)
);
CREATE TABLE catalog.catalog_versions (
 release_id bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
 parent_id bigint REFERENCES catalog.catalog_versions(release_id),
 published_at timestamptz NOT NULL DEFAULT now(), is_current boolean NOT NULL DEFAULT false,
 graph_status text NOT NULL DEFAULT 'pending' CHECK(graph_status IN ('pending','ready','failed')),
 note text
);
CREATE UNIQUE INDEX catalog_one_current_version ON catalog.catalog_versions(is_current) WHERE is_current;
CREATE TABLE catalog.evidence (
 release_id bigint NOT NULL REFERENCES catalog.catalog_versions(release_id),
 evidence_id text NOT NULL, batch_id text NOT NULL, item_key text NOT NULL,
 source_kind text NOT NULL, url text NOT NULL, locator text NOT NULL DEFAULT '',
 captured_at timestamptz NOT NULL, usage_scope text NOT NULL, excerpt text NOT NULL DEFAULT '',
 scope_note text NOT NULL DEFAULT '',
 PRIMARY KEY(release_id,evidence_id),
 FOREIGN KEY(batch_id,item_key) REFERENCES catalog.collection_items(batch_id,item_key)
);
CREATE TABLE catalog.devices (
 release_id bigint NOT NULL REFERENCES catalog.catalog_versions(release_id),
 variant_id text NOT NULL, model_id text NOT NULL, variant_code text NOT NULL,
 brand text NOT NULL, display_name text NOT NULL, category text NOT NULL,
 aliases text[] NOT NULL DEFAULT '{}', region text, retail_model text, hardware_revision text,
 power text, specs jsonb NOT NULL DEFAULT '{}', independent_units integer NOT NULL DEFAULT 1 CHECK(independent_units>0),
 evidence_id text NOT NULL, PRIMARY KEY(release_id,variant_id),
 UNIQUE(release_id,model_id,variant_code),
 FOREIGN KEY(release_id,evidence_id) REFERENCES catalog.evidence(release_id,evidence_id)
);
CREATE UNIQUE INDEX catalog_device_retail_identity ON catalog.devices(release_id,brand,region,retail_model,coalesce(hardware_revision,'?')) WHERE retail_model IS NOT NULL;
CREATE TABLE catalog.device_identifiers (
 release_id bigint NOT NULL, binding_id text NOT NULL, variant_id text NOT NULL,
 namespace text NOT NULL, raw_value text NOT NULL, normalized_value text NOT NULL,
 spec_urn text, evidence_id text NOT NULL,
 PRIMARY KEY(release_id,binding_id),
 FOREIGN KEY(release_id,variant_id) REFERENCES catalog.devices(release_id,variant_id),
 FOREIGN KEY(release_id,evidence_id) REFERENCES catalog.evidence(release_id,evidence_id),
 CHECK(namespace<>'miot' OR spec_urn IS NOT NULL)
);
CREATE INDEX catalog_identifier_lookup ON catalog.device_identifiers(release_id,namespace,normalized_value);
CREATE TABLE catalog.protocols (
 release_id bigint NOT NULL, protocol_id text NOT NULL, code text NOT NULL, layer text NOT NULL,
 name text NOT NULL, evidence_id text NOT NULL, PRIMARY KEY(release_id,protocol_id), UNIQUE(release_id,code),
 FOREIGN KEY(release_id,evidence_id) REFERENCES catalog.evidence(release_id,evidence_id)
);
CREATE TABLE catalog.device_protocols (
 release_id bigint NOT NULL, interface_id text NOT NULL, variant_id text NOT NULL,
 protocol_id text NOT NULL, protocol_version text, role text, purpose text NOT NULL,
 frequency text, evidence_id text NOT NULL, PRIMARY KEY(release_id,interface_id),
 FOREIGN KEY(release_id,variant_id) REFERENCES catalog.devices(release_id,variant_id),
 FOREIGN KEY(release_id,protocol_id) REFERENCES catalog.protocols(release_id,protocol_id),
 FOREIGN KEY(release_id,evidence_id) REFERENCES catalog.evidence(release_id,evidence_id)
);
CREATE TABLE catalog.device_capabilities (
 release_id bigint NOT NULL, spec_urn text NOT NULL, siid integer NOT NULL CHECK(siid>0),
 member_kind text NOT NULL CHECK(member_kind IN ('property','event','action')),
 iid integer NOT NULL CHECK(iid>0), service_code text NOT NULL, member_code text NOT NULL,
 access text[] NOT NULL DEFAULT '{}', value_format text, parameters jsonb NOT NULL DEFAULT '{}',
 evidence_id text NOT NULL, PRIMARY KEY(release_id,spec_urn,siid,member_kind,iid),
 FOREIGN KEY(release_id,evidence_id) REFERENCES catalog.evidence(release_id,evidence_id)
);
CREATE TABLE catalog.platforms (
 release_id bigint NOT NULL, platform_id text NOT NULL, name text NOT NULL, region text,
 evidence_id text NOT NULL, PRIMARY KEY(release_id,platform_id),
 FOREIGN KEY(release_id,evidence_id) REFERENCES catalog.evidence(release_id,evidence_id)
);
CREATE TABLE catalog.device_relations (
 release_id bigint NOT NULL, fact_id text NOT NULL, subject_id text NOT NULL,
 relation text NOT NULL, object_id text, platform_id text, capability text, value jsonb,
 verdict text NOT NULL CHECK(verdict IN ('supports','denies')), protocol_id text,
 via_gateway_id text, integration text NOT NULL, mode text NOT NULL,
 conditions jsonb NOT NULL DEFAULT '{}', evidence_ids text[] NOT NULL,
 PRIMARY KEY(release_id,fact_id),
 FOREIGN KEY(release_id,subject_id) REFERENCES catalog.devices(release_id,variant_id),
 FOREIGN KEY(release_id,object_id) REFERENCES catalog.devices(release_id,variant_id),
 FOREIGN KEY(release_id,via_gateway_id) REFERENCES catalog.devices(release_id,variant_id),
 FOREIGN KEY(release_id,platform_id) REFERENCES catalog.platforms(release_id,platform_id),
 FOREIGN KEY(release_id,protocol_id) REFERENCES catalog.protocols(release_id,protocol_id),
 CHECK(cardinality(evidence_ids)>0)
);
CREATE INDEX catalog_relation_subject ON catalog.device_relations(release_id,subject_id,relation);
CREATE INDEX catalog_relation_object ON catalog.device_relations(release_id,object_id,relation) WHERE object_id IS NOT NULL;
CREATE TABLE catalog.relation_evidence (
 release_id bigint NOT NULL, fact_id text NOT NULL, evidence_id text NOT NULL,
 PRIMARY KEY(release_id,fact_id,evidence_id),
 FOREIGN KEY(release_id,fact_id) REFERENCES catalog.device_relations(release_id,fact_id),
 FOREIGN KEY(release_id,evidence_id) REFERENCES catalog.evidence(release_id,evidence_id)
);
CREATE TABLE catalog.device_prices (
 release_id bigint NOT NULL, price_id text NOT NULL, variant_id text NOT NULL,
 amount_fen bigint NOT NULL CHECK(amount_fen>=0 AND amount_fen<=9007199254740991),
 currency text NOT NULL CHECK(currency='CNY'), channel text NOT NULL,
 observed_at timestamptz, is_reference boolean NOT NULL DEFAULT false, evidence_id text NOT NULL,
 PRIMARY KEY(release_id,price_id),
 FOREIGN KEY(release_id,variant_id) REFERENCES catalog.devices(release_id,variant_id),
 FOREIGN KEY(release_id,evidence_id) REFERENCES catalog.evidence(release_id,evidence_id)
);
CREATE UNIQUE INDEX catalog_one_reference_price ON catalog.device_prices(release_id,variant_id) WHERE is_reference;
COMMIT;
