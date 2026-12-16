CREATE TABLE IF NOT EXISTS td_pair_checkpoint (
  scope text PRIMARY KEY,
  first_block bigint NOT NULL,
  next_block bigint NOT NULL,
  last_hash text NOT NULL,
  last_ordinal bigint NOT NULL,
  updated_at timestamptz NOT NULL DEFAULT now(),
  CHECK (next_block > first_block)
);
CREATE TABLE IF NOT EXISTS td_pairs (
  scope text NOT NULL,
  pair text NOT NULL,
  token0 text NOT NULL,
  token1 text NOT NULL,
  created_block bigint NOT NULL,
  block_hash text NOT NULL,
  ordinal bigint NOT NULL,
  PRIMARY KEY(scope, pair),
  UNIQUE(scope, ordinal),
  UNIQUE(scope, token0, token1),
  CHECK(token0 < token1)
);
CREATE INDEX IF NOT EXISTS td_pairs_token0 ON td_pairs(scope, token0, created_block DESC);
CREATE INDEX IF NOT EXISTS td_pairs_token1 ON td_pairs(scope, token1, created_block DESC);
