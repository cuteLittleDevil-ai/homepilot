CYPHER 25
CREATE INDEX catalog_model_lookup IF NOT EXISTS
FOR (m:Model) ON (m.version, m.modelId);
