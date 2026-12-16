# TokenDNA architecture

One Go executable exposes a CLI and a local HTTP server. Both use the same scan and rendering code. The Solidity extractor runs as a child process. The external Fee-on-Transfer project owns its contracts, deployments and Foundry tests.

## Repository layout

```text
main.go                      CLI flags, files and server startup
internal/
  app/                       Scan request, orchestration and result envelope
  httpapi/                   HTTP routing, admission control and response headers
  analysis/                  Local source analysis and fixture replay rules
  bsc/                       Block pinning, JSON-RPC, V2 accounting and Sourcify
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
- The adapter uses selector `0x01bb5ee9` for `validateV2ByPool(address,address,uint256)`. The return value is a dynamic tuple of three uint256 rates and a uint8 status array. Only the single code `[0]` enables rates.
- The renderer presents the measurement under `Snapshot.Fees`. A transfer delta alone cannot establish a pool burn, so fee results do not modify the eight-position fingerprint.
- The operating process supplies the validator address. API callers can choose the token, quote and amount. They cannot override the validator or RPC endpoint.

## Integration sequence

1. **Implemented** — optional single-pair V2 probe, shared CLI and HTTP output, synthetic ABI tests and mocked RPC integration.
2. **Verified on Anvil** — [BSC fork tests](../tests/e2e/README.md) compare the adapter with direct validator calls at the same block, pool and raw amount. The failure case checks that unavailable rates stay distinct from measured zeros.
3. **Later** — add V3 pool resolution before enabling V3 probes. V4 and Infinity require pool IDs and singleton-specific accounting. Give each family a dedicated adapter when its pool identity and fixtures are available.
4. **History** — persist measurements with chain ID, block hash, token, pool, validator, amount and adapter version. Add a worker only when scans need scheduling or retries outside a request.
