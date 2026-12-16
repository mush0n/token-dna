# TokenDNA

TokenDNA traces balance changes in Solidity source code to detect a specific token behavior called **pool burn on sell**.

## Motivation

**When a seller transfers 100 tokens and 30 tokens go to a burn address, whose balance drops by 30?**

The MEMEBTC example in the project blueprint inspired this question. Two contracts can both credit the burn address and call `sync()`. To tell them apart, TokenDNA checks which account pays for the burn and when the pool updates its reserves.

The diagram uses a [synthetic Solidity fixture](fixtures/Pool.sol). The original MEMEBTC source and deployment address were unavailable for verification. The example assumes sufficient balances and a V2 pool that updates its reserves on `sync()`.

```mermaid
sequenceDiagram
    participant S as Seller
    participant T as Token ledger
    participant P as V2 pool
    participant D as Burn address
    S->>T: Transfer 100 tokens to the pool
    Note over T,P: The pool starts with 1,000 tokens
    T->>T: Debit the pool by 100 × 3000 / 10000 = 30
    T->>D: Credit 30 tokens
    T->>P: sync()
    Note over T,P: The pool records a reserve of 970 tokens
    T->>T: Debit the seller by 100 tokens
    T->>P: Credit 100 tokens to the pool
    Note over T,P: The pool holds 1,070 tokens before the swap
```

| Fixture | Who pays the 30 tokens? | Pool balance at sync | Pool balance after receiving 100 | Result |
|---|---|---:|---:|---|
| [Pool](fixtures/Pool.sol) | Pool | 970 | 1,070 | DETECTED |
| [Wallet](fixtures/Wallet.sol) | Seller, on top of the 100 transferred | 1,000 | 1,100 | UNKNOWN |
| [Plain](fixtures/Plain.sol) | No burn | No sync | 1,100 | UNKNOWN |

In these fixtures, a burn transfers tokens to a burn address. Total supply stays unchanged.

## Current architecture

```mermaid
flowchart TD
    A[CLI · Solidity file] --> C
    B[POST /v1/scans · raw source] --> C
    C[Go · enforce 256 KiB limit and compute SHA-256] --> D[Node.js · child process with a 12-second timeout]
    D --> E[solc-js 0.8.39 · AST and declaration IDs]
    E --> F[TypeScript · identify the ledger through balanceOf]
    F --> G[Trace internal calls from transfer and map arguments]
    G --> H[JSON facts · writes, amounts, sync calls, lines and call paths]
    H --> I{Go · do the order and amounts match?}
    I -->|Yes| J[DETECTED · burn rate from source]
    I -->|No| K[UNKNOWN]
    E -->|Compiler error or unsupported code| K
    J --> L[JSON report · activation UNKNOWN]
    K --> L
```

The [Go rule](main.go) looks for the following sequence.

1. The contract checks whether the recipient matches a stored address.
2. It debits the recipient and credits the burn address by the same amount.
3. It calls `sync()` on the recipient.
4. It debits the seller and credits the recipient with the full transfer amount.

The [TypeScript extractor](analyzer.mts) follows declaration IDs, so renaming a helper or variable preserves the match. In the pool fixture, `Path: [10, 12]` traces the branch on line 10 to the helper call on line 12. `Line: 19` identifies the debit inside that helper. `Src` records the byte offset, byte length and source file index.

## Feature roadmap

Green shows features available locally. Gray shows planned work.

```mermaid
flowchart LR
    subgraph Input[Collection]
      A[Local Solidity source]
      B[BSC address] --> C[Verified source and bytecode at a pinned block]
    end
    subgraph Analysis[Analysis]
      D[AST and call paths] --> E[Pool burn detection]
      D --> F[Tax rules, sell restrictions and admin privileges]
      C --> G[V2 pair verification and state snapshot]
      G --> H[Anvil fork and execution traces]
    end
    A --> D
    C --> D
    E --> I[JSON report with evidence]
    I --> J[Token fingerprints and family similarity]
    F --> J
    H --> J
    J --> K[PostgreSQL · scan history]
    L[PairCreated events and chain reorganizations] --> M[Job queue and workers]
    M --> B
    K --> N[Dashboard and watchlist]
    N --> O[Change alerts via SSE or webhooks]
    classDef live fill:#bbf7d0,stroke:#15803d,color:#052e16
    classDef future fill:#e2e8f0,stroke:#64748b,color:#0f172a
    class A,D,E,I live
    class B,C,F,G,H,J,K,L,M,N,O future
```

## Quick start

Use Go 1.23+ and Node.js 22.18+ or 24. Run these commands from the repository root. If `GOROOT` points to an older Go installation, run `unset GOROOT` in the current shell first.

```sh
npm ci --ignore-scripts
go test -count=1 ./...
go run . fixtures/Pool.sol
go run . serve
```

In a second terminal, submit the wallet fixture from the repository root.

```sh
curl -H 'Content-Type: application/octet-stream' \
  --data-binary @fixtures/Wallet.sol http://127.0.0.1:18761/v1/scans
```

## Scope and limitations

Use trusted local source files only. The API listens on loopback and handles one request at a time. The Node.js process has a heap limit and runs without an operating system sandbox.

- **DETECTED** means the source matches the accounting pattern. The rule treats the recipient of `sync()` as a potential pool. It cannot verify the factory, prove branch reachability or confirm live activity. A contract that mimics a pool can trigger a match.
- **UNKNOWN** covers unmatched patterns, unsupported code and analysis errors. It gives no assurance of safety. Activation stays unknown until runtime evidence is available.
- The current rule handles a simple `transfer` in one contract with one sell branch and a constant burn rate. It can miss other implementations. The analyzer does not yet support `transferFrom`, imports, inheritance, modifiers, proxies or full control-flow analysis.
