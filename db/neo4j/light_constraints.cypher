// Run only in the independent homepilot-light database.
CREATE CONSTRAINT light_snapshot IF NOT EXISTS
FOR (s:LightSnapshot) REQUIRE s.revision IS UNIQUE;

CREATE CONSTRAINT light_entity IF NOT EXISTS
FOR (e:LightEntity) REQUIRE (e.revision, e.name) IS UNIQUE;
