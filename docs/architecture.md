# TokenDNA architecture

One Go executable exposes a CLI and a local HTTP server. Both use the same scan and rendering code. The Solidity extractor runs as a child process. The external Fee-on-Transfer project owns its contracts, deployments and Foundry tests.

## Repository layout

```text
main.go                      CLI flags, files and server startup
contracts/fee-detector/      Pinned Git submodule for local TokenValidator builds
internal/
  app/                       Scan request, orchestration and result envelope
  httpapi/                   HTTP routing, admission control and response headers
  analysis/                  Local source analysis and fixture replay rules
  bsc/                       Block pinning, JSON-RPC, V2 accounting and Sourcify
  indexer/                   Factory backfill, PostgreSQL and checkpoints
  discovery/                 V2 PairCreated log scanning and coverage
  fees/                      TokenValidator ABI, status codes and typed rates
  report/                    JSON rendering and embedded HTML template
analyzer/extract.mts         Solidity AST to source facts
fixtures/                    Synthetic Solidity and replay inputs
docs/                        Architecture and integration decisions
```

Package tests live next to the code they exercise. The root integration test runs the Node extractor from the repository root. Run local source scans from that directory so Node can resolve the extractor and solc installation.

## Data flow

```mermaid
flowchart TD
    CLI[CLI] --> A[app.Run]
    HTTP[httpapi.Handler] --> A
    A -->|Local source or replay| S[analysis]
    S -->|Local source only| N[Node extractor]
    A -->|BSC| B[bsc.Collect]
    B --> R[RPC and V2 pair checks]
    B --> V[Sourcify metadata]
    B -->|Optional raw amount| F[fees.Measure]
    F -->|Read-only call at pinned block| T[External TokenValidator V2]
    S --> O[app.Result]
    B --> O
    O --> J[report.Render]
    J --> X[JSON or HTML]
```

## Integration boundaries

- The collector owns the block and checks its hash again after the optional fee call. The fee adapter receives a narrow RPC function and never selects a network, discovers a pool or loads credentials.
- The adapter uses selector `0x01bb5ee9` for `validateV2ByPool(address,address,uint256)`. The return value is a dynamic tuple of three uint256 rates and a uint8 status array. Only the single code `[0]` enables complete rates. Codes 5–7 retain successful legs in `Partial`. If the single call fails, a single-item batch at the same block allows the validator to classify a revert. A failed RPC without a typed response remains unknown.
- The renderer presents the measurement under `Snapshot.Fees`. A transfer delta alone cannot establish a pool burn, so fee results do not modify the eight-position fingerprint.
- The operating process supplies the validator address. API callers can choose the token, quote and amount. They cannot override the validator or RPC endpoint.

## Integration sequence

1. **Implemented** — optional single-pair V2 probe, shared CLI and HTTP output, synthetic ABI tests and mocked RPC integration.
2. **Verified on Anvil** — [BSC fork tests](../tests/e2e/README.md) compare the adapter with direct validator calls at the same block, pool and raw amount. The failure case checks that unavailable rates stay distinct from measured zeros.
3. **Later** — add V3 pool resolution before enabling V3 probes. V4 and Infinity require pool IDs and singleton-specific accounting. Give each family a dedicated adapter when its pool identity and fixtures are available.
4. **History** — persist measurements with chain ID, block hash, token, pool, validator, amount and adapter version. Add a worker only when scans need scheduling or retries outside a request.

## V2 comparison

```mermaid
flowchart TD
    A[Token address] --> B[Pin BSC block and code hash]
    B --> T0[PairCreated · token0]
    B --> T1[PairCreated · token1]
    B --> PG[PostgreSQL pair index]
    PG --> C[Merge by quote]
    T0 --> C
    T1 --> C
    B -->|Fallback quotes| C
    C --> D[Factory getPair per quote]
    D --> E[Verify token0, token1 and factory]
    D -->|Zero address| F[Absent]
    E -->|Verified| G[TokenValidator at pinned block]
    E -->|Unresolved| H[Unknown]
    G -->|Failure| H
    G -->|Success| I[Measured rates]
    I --> J[Spread across measured rows]
    H --> K[Recheck block hash]
    F --> K
    J --> K
    K -->|Stable| L[JSON or HTML comparison]
    K -->|Changed| M[Discard comparison]
```

The collector limits parallel lookups to three, keeps quote order stable and allows extra time for lazy fork reads. Each comparison uses one block selection. The single-pair endpoint keeps its previous behavior. Discovery scans backward in 2,000-block ranges, querying both indexed positions. A failed request is split in half once. If the first range yields no successful queries or usable events, the scan stops early. Removed logs are ignored. Candidates are deduplicated by quote within one factory and input token. The fallback list stays active even after a successful scan because a pool can predate the window. Event-only candidates are ordered newest first. The optional [historical index](indexer.md) supplies older matches before on-chain verification. Scan history and the pair index have separate lifecycles.
