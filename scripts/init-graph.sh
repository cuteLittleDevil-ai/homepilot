#!/bin/sh
# Bootstrap only. SET replaces *all* constraints, so never run it on a used graph.
set -eu
cd "$(dirname "$0")/.."

cypher() {
  docker compose exec -T neo4j sh -ec '
    NEO4J_USERNAME=neo4j
    NEO4J_PASSWORD=$(cut -d/ -f2- /run/secrets/neo4j_auth)
    export NEO4J_USERNAME NEO4J_PASSWORD
    exec cypher-shell --non-interactive --format plain -d neo4j
  '
}

state=$(cypher <<'CYPHER'
CYPHER 25 SHOW CONSTRAINTS YIELD name RETURN count(*) AS constraints;
CYPHER 25 MATCH (n) RETURN count(n) AS nodes;
CYPHER
)
if [ "$state" != "$(printf 'constraints\n0\nnodes\n0')" ]; then
  echo 'Refusing GRAPH TYPE SET: expected an empty neo4j database without constraints.' >&2
  exit 1
fi
cypher < db/neo4j/001_graph_type.cypher
cypher < db/neo4j/002_indexes.cypher
cypher <<'CYPHER'
CALL db.awaitIndexes(60);
CYPHER 25 SHOW CONSTRAINTS YIELD type RETURN type, count(*) AS total ORDER BY type;
CYPHER
