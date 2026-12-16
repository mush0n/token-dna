# Historical PancakeSwap V2 pair index

The indexer reads every PairCreated log from the PancakeSwap V2 factory on BSC (chain 56). The default first block is **6,809,737**, from the [factory deployment record](https://sourcify.dev/server/v2/contract/56/0xca143ce32fe78f1f7019d7d551a6402fc5350c73?fields=deployment). Each invocation takes a fixed target at head minus 15. Run again to catch up.

## Local PostgreSQL 16

Run from the repository root. Create the credentials once. Keep the same password when restarting the existing volume. The shell file is ignored by Git.

```sh
if [ ! -e .env.indexer ]; then
  (umask 077; printf 'TOKENDNA_DB_PASSWORD=%s\n' "$(openssl rand -hex 24)" > .env.indexer)
fi
docker compose --env-file .env.indexer up -d --wait postgres
. ./scripts/local-db.sh
```

The database listens on 127.0.0.1:55436. Use `docker compose --env-file .env.indexer stop postgres` to stop it while retaining data. Alternatively, set `TOKENDNA_DATABASE_URL` directly for an existing PostgreSQL database. The backfill command creates the tables and indexes in [schema.sql](../internal/indexer/schema.sql).

## Backfill and resume

Use a provider with historical eth_getLogs **and** eth_getBlockByNumber support. [BNB Chain documents restrictions on public RPCs](https://docs.bnbchain.org/bnb-smart-chain/developers/json_rpc/json-rpc-endpoint/). Set `BSC_LOG_RPC_URL` in the environment or add a quoted shell assignment to .env.indexer and source the helper again. By default, logs use `BSC_RPC_URL`. Both providers must agree on the chain and the batch end hash.

```sh
. ./scripts/local-db.sh
go run . backfill -chunk 1000
```

Use `-chunk 100 -delay 32s` for a provider with small requests and low quotas. The delay applies between commits. Each batch uses several RPC requests. Reduce the chunk size if a provider rejects the range or the response exceeds 32 MiB. Use `-to HEIGHT` to stop at an inclusive block. Only use `-from HEIGHT` to initialize a deliberately partial index in a separate `TOKENDNA_INDEX_NAMESPACE`. Keep Anvil and canonical chain data in different namespaces.

Ctrl+C stops the worker. Rerun the same command to resume at next_block. No background worker runs after exit. Inspect progress with the following query.

```sh
docker compose --env-file .env.indexer exec -T postgres psql -U tokendna -c \
  'SELECT scope, first_block, next_block, last_ordinal, updated_at FROM td_pair_checkpoint;'
```

## Consistency and recovery

- Each batch sorts events by the factory's one-based ordinal, checks continuity, and stores the two tokens, pair, creation block, block hash and ordinal. A partial index can start with a higher ordinal. The last ordinal is not a row count for partial indexes.
- PostgreSQL COPY and checkpoint advancement share one transaction. Empty successful ranges also advance. A transaction-scoped lock and cursor comparison reject stale writers.
- A failed RPC, malformed log, discontinuity, SQL error or hash mismatch stops the job. A provider silently returning an empty array can hide missing events until a later ordinal reveals a gap. Use a reliable historical provider. On a confirmed gap or reorg, rebuild in a new namespace. There is no automatic rewind.
- The index covers only the stored interval. A recent log scan and the older index can have an unscanned gap. READY means the saved hash was verified, not that history has reached the chain head.

## Pair discovery

With the database environment set, use the existing `compare` command or HTTP server. The collector checks the saved block hash, queries both token columns at the pinned height and scans the uncovered recent window. It retains getPair fallback and validates each candidate on chain. Database failures and mismatched hashes fall back to RPC discovery. The report includes `Comparison.Index`, log coverage and per-row provenance. Indexed rows use `Source: PostgreSQL`.

The database stores all ingested pairs. Each request fetches the newest 48 indexed matches and flags truncation. The existing 48-candidate cap includes fallback and recent candidates. Check both Index.Truncated and Discovery.Omitted.

## Integration test

```sh
. ./scripts/local-db.sh
E2E_INDEX_HTML=reports/indexed-pairs.html python3 tests/e2e/bsc_fork.py
```

Create the reports directory first or omit E2E_INDEX_HTML. The [fork test](../tests/e2e/README.md) assigns a unique namespace. It indexes local factory events, forces a log failure, resumes, verifies a no-op rerun and compares both pools with RPC logs disabled.
