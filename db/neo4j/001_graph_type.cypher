// Bootstrap an empty database only. SET replaces all existing constraints.
CYPHER 25
ALTER CURRENT GRAPH TYPE SET {
  (m:Model => {
    version :: INTEGER, variantId :: STRING, modelId :: STRING NOT NULL,
    name :: STRING NOT NULL, sku :: STRING NOT NULL
  }) REQUIRE (m.version, m.variantId) IS KEY,

  (b:Brand => {version :: INTEGER, brandId :: STRING})
    REQUIRE (b.version, b.brandId) IS KEY,
  (p:Protocol => {version :: INTEGER, code :: STRING, name :: STRING})
    REQUIRE (p.version, p.code) IS KEY,
  (s:Platform => {version :: INTEGER, platformId :: STRING, name :: STRING})
    REQUIRE (s.version, s.platformId) IS KEY,
  (c:Capability => {version :: INTEGER, capabilityId :: STRING})
    REQUIRE (c.version, c.capabilityId) IS KEY,
  (e:Evidence => {
    version :: INTEGER, evidenceId :: STRING, url :: STRING NOT NULL,
    kind :: STRING NOT NULL, locator :: STRING
  }) REQUIRE (e.version, e.evidenceId) IS KEY,

  (:Model)-[:OF_BRAND => {
    version :: INTEGER NOT NULL, evidenceId :: STRING NOT NULL
  }]->(:Brand),
  (:Model)-[:DECLARES => {
    version :: INTEGER NOT NULL, specUrn :: STRING NOT NULL,
    siid :: INTEGER NOT NULL, iid :: INTEGER NOT NULL,
    memberKind :: STRING NOT NULL, access :: LIST<STRING NOT NULL>,
    evidenceId :: STRING NOT NULL
  }]->(:Capability),
  (:Model)-[:CITES => {
    version :: INTEGER NOT NULL, factId :: STRING NOT NULL
  }]->(:Evidence),

  // Reserved for reviewed protocol, platform and pairing evidence.
  (:Model)-[:SUPPORTS_PROTOCOL => {
    version :: INTEGER NOT NULL, role :: STRING, protocolVersion :: STRING,
    evidenceId :: STRING NOT NULL
  }]->(:Protocol),
  (:Model)-[:SUPPORTS_PLATFORM => {
    version :: INTEGER NOT NULL, integration :: STRING NOT NULL,
    mode :: STRING NOT NULL, verdict :: STRING NOT NULL
  }]->(:Platform),
  (:Model)-[:PAIRS_WITH => {
    version :: INTEGER NOT NULL, factId :: STRING NOT NULL,
    integration :: STRING NOT NULL, verdict :: STRING NOT NULL, protocolId :: STRING
  }]->(:Model)
};
