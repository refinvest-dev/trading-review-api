-- The committed state of the Snowflake ID allocator, one row per node (ADR-0002, ADR-0006). Both Go modules issue
-- their IDs from it, so the shared platform owns it. It depends on no other table. No environment applies it yet.

-- This file adds no row. Next never creates one either: a node without a row issues no ID. The operator writes the
-- row of each node, starting above every ID that the node has already issued.
CREATE TABLE trading_review_snowflake_nodes (
    node_id smallint PRIMARY KEY CHECK (node_id BETWEEN 0 AND 1023),
    last_millisecond bigint NOT NULL CHECK (last_millisecond BETWEEN -1 AND 2199023255551),
    sequence integer NOT NULL CHECK (sequence BETWEEN 0 AND 4095),
    CHECK (last_millisecond >= 0 OR sequence = 0)
);
