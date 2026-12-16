# TokenDNA

**Does the same token charge different fees across PancakeSwap V2 pools?** Paste one BSC token address into the Go web app. TokenDNA finds candidate pools, verifies them on-chain and compares buy, sell and wallet transfer fees at one block.

[Run locally](#run-locally) · [Architecture](#architecture) · [Request sequence](#request-sequence) · [Read results](#read-results) · [Pair index](#historical-pair-index) · [Development](#development)

## Run locally

Run commands from the repository root with **Go 1.23+**. Choose one server below. Both listen on [127.0.0.1:18761](http://127.0.0.1:18761/). Stop the current server with Ctrl+C before switching.

### 1. Explore recorded examples

```sh
go run . serve
```

Open [BIB](http://127.0.0.1:18761/?demo=bib) for a saved fork result, or try [Buy failed](http://127.0.0.1:18761/?demo=buy), [Sell failed](http://127.0.0.1:18761/?demo=sell) and [Transfer failed](http://127.0.0.1:18761/?demo=transfer) for simulated failure cases. These examples work without Node.js, PostgreSQL or a validator.

### 2. Check a token on a local BSC fork

Install Python 3.9+, Foundry (Anvil, Forge and Cast) and cache Solidity 0.8.18 for the offline build. The runner initializes the pinned [Fee Detector](contracts/fee-detector) and its nested dependencies on first use. A normal Git clone is enough. The first run needs Git and network access unless you cloned with `--recurse-submodules`.

```sh
git clone https://github.com/mush0n/token-dna.git
cd token-dna
python3 tests/e2e/bsc_fork.py --serve
```

Already cloned? Run only the Python command from the repository root. After pulling a dependency update, run `git submodule update --init --recursive`.

The [runner](tests/e2e/README.md) forks BSC, deploys TokenValidator **only to Anvil**, mines 15 blocks and starts the Go server. No wallet or mainnet deployment is required. Set `BSC_FORK_URL` to override the public upstream or `BSC_FORK_BLOCK` to reproduce a specific height.

1. Open the [fee checker](http://127.0.0.1:18761/). The initial cards still show a recorded example.
2. Paste `0x3CB20d96E866D128BC469a6e66505d46D7F9BaBa` (BIB) and select **Check fees** to run a new comparison.
3. Check the measured count and coverage before comparing cards. Results can change with the fork height and RPC availability.

For JSON, leave the server running and use a second terminal.

```sh
TOKEN=0x3CB20d96E866D128BC469a6e66505d46D7F9BaBa
curl -fsS "http://127.0.0.1:18761/v1/bsc/$TOKEN/compare?amount=10000"
```

Already running a fork? Set `BSC_RPC_URL` to its RPC endpoint and `BSC_TOKEN_VALIDATOR` to the validator address on that fork, then run `go run . serve`. The Python runner sets these variables only for its child process.

## Architecture

The browser submits an HTML form. The Go server renders the cards with `html/template`. The CLI and JSON API call the same [application code](internal/app/). Python manages the disposable fork. Node.js is used only for local Solidity analysis.

```mermaid
flowchart TD
    Web[Browser] --> HTTP[Go HTTP server]
    API[API client] --> HTTP
    HTTP --> App[internal/app]
    CLI[Go CLI] --> App
    App --> BSC[internal/bsc · snapshot and comparison]
    BSC --> Discovery[internal/discovery · recent logs]
    BSC --> Index[internal/indexer · historical lookup]
    Index --> DB[(PostgreSQL · optional)]
    Worker[Go backfill command] --> DB
    Worker --> History[BSC historical RPC]
    BSC --> Fees[internal/fees · validator adapter]
    Discovery --> RPC[Anvil · BSC fork]
    BSC -->|Factory and pool reads| RPC
    Fees -->|eth_call| Validator[TokenValidator on Anvil]
    RPC -->|Fetch state on demand| Upstream[BSC upstream RPC]
    App --> Analysis[internal/analysis · source or replay]
    Analysis -->|Solidity only| AST[Node.js and solc-js]
    App --> Report[internal/report · HTML or JSON]
```

The [package map](docs/architecture.md) describes the code boundaries. PostgreSQL stores pair creation events and checkpoints. Each comparison reads current measurements at its pinned block.

## Request sequence

A V2 factory needs **two** token addresses for `getPair`. To start with just BIB, TokenDNA searches both token positions in `PairCreated` events and adds common counterpart tokens such as USDT. It then asks the factory to verify each combination.

```mermaid
sequenceDiagram
    actor User
    participant Go as Go fee checker
    participant DB as PostgreSQL
    participant RPC as Anvil RPC
    participant V as TokenValidator
    User->>Go: Check fees for BIB
    Go->>RPC: Check chain 56, pin block and read token metadata
    opt Historical index configured
        Go->>DB: Look up BIB as token0 or token1
        DB-->>Go: Candidate pairs and checkpoint
    end
    opt Recent window has uncovered blocks
        Go->>RPC: Scan PairCreated in both positions
    end
    Go->>Go: Merge and deduplicate with fallback tokens
    loop Each candidate at the pinned block
        Go->>RPC: getPair and verify factory, token0 and token1
        alt Verified pool
            Go->>RPC: eth_call with the same raw amount
            RPC->>V: validateV2ByPool
            V-->>RPC: Rates or failure codes
            RPC-->>Go: Encoded result or call error
        else Missing or unverifiable pool
            Go->>Go: Record ABSENT or UNKNOWN
        end
    end
    Go->>RPC: Recheck pinned block hash
    Go-->>User: Pair cards, fee spreads and coverage
```

## Read results

In **BIB / USDT**, BIB is the token being tested. USDT is the other asset in the pool. Buy measures BIB received from the pool, sell measures BIB sent back to the pool, and transfer measures BIB sent to a reference address.

| Card value | Meaning |
|---|---|
| 0.00% | The probe succeeded and measured zero fee for that leg. |
| Failed | The validator attempted the transfer and reported failure. |
| — | The validator skipped this leg, for example after a failed buy. |
| Unresolved | The pair lacks a complete measurement and is excluded from spreads. |

For example, if two pools show 2% and 5% sell fees and a third fails, the sell spread is **3 percentage points (300 bps)**. The failed pool stays unresolved. Only complete results count toward `SAME` or `DIFFERENT`. A matching result can still have partial discovery coverage.

## Analysis modes

| Input | Evidence | Supported findings |
|---|---|---|
| BSC token address | Pinned bytecode, source metadata, supply, V2 pair, balances and reserves | Optional V2 fee measurement. All eight behavior rules remain unknown. |
| Trusted Solidity file | Compiler AST, line numbers and call paths | Pool burn only |
| Synthetic JSON replay | Ordered observations from a test scenario | Eight fixture rules |

These modes run independently. A replay result cannot establish behavior for a deployed address.

See [Project structure and integration plan](docs/architecture.md) for package boundaries and the V2 adapter.

## Historical pair index

For older pools, run the optional backfill separately. It reads factory events from block **6,809,737** on a fresh index, commits each batch and its next block together, and exits at a fixed target. Rerun to resume or catch up. A saved checkpoint can leave a gap before the recent scan window.


[Set up PostgreSQL and resume a factory backfill](docs/indexer.md). After database setup, run `go run . backfill -chunk 1000` with a historical log provider. Set `TOKENDNA_DATABASE_URL` in the CLI or server environment to include indexed pairs in comparisons.

## CLI and discovery settings

Supply one token address. The [local Anvil runner](tests/e2e/README.md) forks BSC, deploys TokenValidator locally, produces a report and shuts down. It requires the Fee Detector checkout and Foundry. Omit `--html` for JSON.

```sh
TOKEN=0x3CB20d96E866D128BC469a6e66505d46D7F9BaBa
python3 tests/e2e/bsc_fork.py --compare "$TOKEN" --html > comparison.html
```

For an existing RPC and validator, set `BSC_RPC_URL` and `BSC_TOKEN_VALIDATOR` before starting the CLI or server.

```sh
go run . compare "$TOKEN"
go run . -amount 10000 -html compare "$TOKEN" > comparison.html
curl -fsS "http://127.0.0.1:18761/v1/bsc/$TOKEN/compare?amount=10000&format=html"
```

The comparison defaults to 10,000 raw units. [Pair discovery](internal/discovery/events.go) scans PancakeSwap V2 `PairCreated` logs for the input token in either indexed position. It merges event quotes with WBNB, USDT, USDC, BUSD, FDUSD and CAKE. Each candidate must pass `getPair`, token and factory checks at the pinned block. If logs are unavailable, configured quotes still work.

- `BSC_LOG_BLOCKS` sets the recent search window. The default is 10,000 blocks and the allowed range is 1–1,000,000. A 12-second discovery budget can limit coverage.
- `BSC_EXTRA_QUOTES` adds comma-separated addresses for older pairs. The fallback list supports 16 distinct quotes including defaults, excluding the input token. The comparison checks up to 48 candidates including event discoveries.
- `Snapshot.Comparison.Discovery` reports the requested block range, query counts, events found after deduplication and omitted candidates. `WINDOW_SCANNED` covers only the requested window. `PARTIAL` or `UNAVAILABLE` indicates incomplete log coverage. Earlier pools outside the PostgreSQL index and configured quotes may be missed.
- Each row identifies its `Source`. Event rows include the pair address and creation block. A mismatch between the event and on-chain pair lookup leaves the row unknown.

The report shows the token name, symbol, decimals and supply when available. In a pair such as **BIB / USDT**, the fees apply to BIB. USDT is the other token in the pool. Transfer measures the fee for sending BIB to the validator’s reference address. Symbols can repeat, so check contract addresses in the details.

Read `Snapshot.Comparison.Pairs` for addresses, verification status, measurements and errors. Each verified pair uses the same amount, validator and block. Missing configuration leaves measurements unknown. No source metadata is requested in comparison mode.

- `Spread` is the maximum minus minimum for each rate in basis points. A spread of 200 bps equals two percentage points.
- `DIFFERENT` means at least one rate varies. `SAME` means all three rates agree across successful measurements. Check `Unknown` for unresolved candidates.
- `INSUFFICIENT_DATA` means fewer than two pairs were measured. Missing pairs and failed calls never count as zero fees.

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

## Solidity analysis sequence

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

The [Go rule](internal/analysis/source.go) looks for the following sequence.

1. The contract checks whether the recipient matches a stored address.
2. It debits the recipient and credits the burn address by the same amount.
3. It calls `sync()` on the recipient.
4. It debits the seller and credits the recipient with the full transfer amount.

The [TypeScript extractor](analyzer/extract.mts) follows declaration IDs, so renaming a helper or variable preserves the match. In the pool fixture, `Path: [10, 12]` traces the branch on line 10 to the helper call on line 12. `Line: 19` identifies the debit inside that helper. `Src` records the byte offset, byte length and source file index.

## Development

Run `python3 tests/e2e/bsc_fork.py` with port 18761 free for the [fork integration suite](tests/e2e/README.md). It starts and stops its own server.


For the full test suite and Solidity analysis, use Go 1.23+ and Node.js 22.18+ or 24. Run from the repository root. If `GOROOT` points to an older Go installation, run `unset GOROOT` first.

```sh
npm ci --ignore-scripts
go test -race -count=1 ./...
go vet ./...
go run . fixtures/Pool.sol
go run . replay fixtures/replay.json
go run . -html replay fixtures/replay.json > /tmp/token-dna.html
go run . bsc 0x55d398326f99059ff775485246999027b3197955
go run . serve
```

The last command starts a loopback server. From another terminal, try the following requests. Append `?format=html` for HTML instead of JSON.

```sh
curl -fsS -H 'Content-Type: application/octet-stream' \
  --data-binary @fixtures/Wallet.sol http://127.0.0.1:18761/v1/scans
curl -fsS -H 'Content-Type: application/json' \
  --data-binary @fixtures/replay.json http://127.0.0.1:18761/v1/replays
curl -fsS http://127.0.0.1:18761/v1/bsc/0x55d398326f99059ff775485246999027b3197955
```

The report envelope now nests the original Solidity result under `Source`. Clients using top-level `Status` should read `Source.Status` or select an ID from `Findings`. The API returns 429 when the shared analysis slot is busy. The web form displays a retry message. Local inputs are limited to 256 KiB.

## BSC snapshots

The [collector](internal/bsc/collector.go) uses a [BNB Chain public endpoint](https://docs.bnbchain.org/bnb-smart-chain/developers/json_rpc/json-rpc-endpoint/) by default. Set `BSC_RPC_URL` to change providers. The provider sees the requested addresses. The collector also sends the token address to [Sourcify](https://sourcify.dev/) for public source metadata. No wallet or signing key is needed.

1. Check chain ID 56. Pin the block 15 heights behind the head. Reject empty code or a changed block hash.
2. Query PancakeSwap V2 for the token and WBNB. Override WBNB with `-quote 0x...` before `bsc`, or use the HTTP query parameter `quote`. A verified pair must return the expected factory and both tokens in sorted order.
3. Read total supply, the pair's token balance and the corresponding reserve at that height. Values are raw decimal strings. An empty string indicates missing data. A zero factory result means `ABSENT` for this quote only. Failed pair checks yield `UNKNOWN`.
4. Attach Sourcify metadata only if chain, address and runtime bytes agree with the snapshot. Preserve the upstream match grade. A null `Verification` means no usable match. The source digest covers the JSON-encoded map of file names to content objects. Remote Solidity is never executed or compiled.

A balance and a reserve measured at a single height cannot establish which transfers occurred. The BSC mode leaves the behavior fingerprint at `????????`.

## Optional Fee-on-Transfer measurement

For a disposable local deployment, run the [Anvil BSC integration suite](tests/e2e/README.md).

Set `BSC_TOKEN_VALIDATOR` to a trusted deployment of TokenValidator on chain 56 in the process running the CLI or server. No deployment address is bundled. Pass an explicit positive raw token amount to opt in.

```sh
go run . -amount 10000 bsc 0x55d398326f99059ff775485246999027b3197955
curl -fsS 'http://127.0.0.1:18761/v1/bsc/0x55d398326f99059ff775485246999027b3197955?amount=10000'
```

The [V2 adapter](internal/fees/v2.go) calls `validateV2ByPool` using the verified pair and pinned block. Without an amount, the collector skips the call and omits `Snapshot.Fees`. With an amount, check `Snapshot.Fees.Status` before reading rates.

- `MEASURED` carries `Rates.BuyBPS`, `Rates.SellBPS` and `Rates.ReferenceBPS`. 100 basis points equal 1%. The reference transfer uses the validator's configured recipient.
- `TRANSFER_FAILED` exposes `Codes` and `Partial`. Failed or untested legs are null. A successful zero remains numeric zero. Partial rows are excluded from fee spreads.
- `UNKNOWN` carries a reason and any returned error codes. Missing configuration, an unverified pair, a failed call or invalid ABI data cannot produce a zero-fee measurement.

| Codes | Buy | Sell | Reference transfer |
|---|---|---|---|
| 5 | Failed | Not attempted | Not attempted |
| 6 | Measured | Failed | Measured |
| 7 | Measured | Measured | Failed |
| 6 and 7 | Measured | Failed | Failed |

The HTML card displays an em dash for untested legs. A failed validator transfer alone cannot establish whether an ordinary swap will fail.

Measurements apply to this amount, pair, validator and block. They exclude gas, slippage and AMM fees. A successful probe does not guarantee a swap or explain the cause of a balance change.

## Replay rules

[The example replay](fixtures/replay.json) contains eight independent synthetic scenarios. Each path must match one complete sequence in [rules.go](internal/analysis/rules.go). Every observation in a path shares a subject and has a positive synthetic line number. The producer supplies semantic observations, including assertions about authorization and caps. The evaluator does not independently establish those assertions.

| Fingerprint position | Rule | Evidence required in a single scenario |
|---|---|---|
| 1 | POOL_BURN_ON_SELL | Equal pool debit and burn credit before sync, followed by matching seller debit and pool credit |
| 2 | UNBOUNDED_TAX | Authorized write above 10,000 basis points, explicit absence of an aggregate cap and the same transfer fee read |
| 3 | SELL_RESTRICTION | A denied sale policy followed by a matching rejection |
| 4 | ASSET_WITHDRAW_PRIVILEGE | External entry, successful role check and positive asset outflow |
| 5 | DEPLOYER_APPROVAL | Constructor actor equals the spender and the approval equals the maximum uint256 |
| 6 | CUSTOM_LP_ACCOUNTING | Matching LP credit and removal check with a required ledger gate on pair transfers |
| 7 | PERSISTENT_PRIVILEGE | A granted role succeeds after ownership changes to the zero address |
| 8 | LP_DIVIDEND | Positive fee, stablecoin proceeds meeting the threshold, positive LP balance and payout within proceeds |

A `1` means a pattern matched. A `?` means insufficient evidence. The synthetic example produces `11111111`. The fingerprint is a coverage summary, not a risk score. Activation remains unknown in every mode.

## Local source limitations

Use trusted local source files only. Node runs with a heap limit and no operating system sandbox. The rule treats the recipient of `sync()` as a potential pool. It cannot prove branch reachability or confirm live activity. A contract that mimics a pool can trigger a match.

The extractor handles a simple `transfer` in one contract with one sell branch and a constant burn rate. It can miss other implementations. It does not support `transferFrom`, imports, inheritance, modifiers, proxies or full control-flow analysis. An unknown result gives no assurance of safety.
