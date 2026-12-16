# Local BSC fork integration test

From the TokenDNA root, run the following command with Go, Python 3.9+, Anvil, Forge, Cast and a cached Solidity 0.8.18 compiler. The runner initializes the pinned `contracts/fee-detector` Git submodule and its dependencies on first use. For offline contract builds, fetch them ahead of time with `git submodule update --init --recursive`. The fork still needs a BSC RPC.

After pulling changes to the pin, run `git submodule update --init --recursive` again. To test a different checkout, set `FEE_DETECTOR_DIR` to its absolute path and initialize its dependencies yourself. This override bypasses the pinned version.

```sh
python3 tests/e2e/bsc_fork.py
```

The test starts a private Anvil process on a temporary loopback port and TokenDNA on 127.0.0.1:18761. Leave the API port free. Both processes stop on exit. The script compiles the local validator offline, uses the BSC constructor configuration and submits contract creation only to the local Anvil account. No wallet or deployed validator is required.

The default upstream is the public BNB Chain RPC. Use `BSC_FORK_URL` for a different read provider and `BSC_FORK_BLOCK` for a fixed height. A historical height may require archive access. Anvil fetches storage lazily. The token-only comparison runs before the direct contract calls. The suite checks CLI, JSON API and HTML, then cross-checks each expected pair with direct calls. The collector also queries Sourcify for metadata.

## Compare a single token

```sh
python3 tests/e2e/bsc_fork.py --compare 0x3CB20d96E866D128BC469a6e66505d46D7F9BaBa --amount 10000 --html > comparison.html
```

This mode runs the CLI without starting the API. The validator exists only for this command. Omit `--html` for JSON. Logs go to stderr.

## Recorded run

Fee Detector commit `826c28d`, BSC fork block `139643668`, local deployment block `139643669`. Mining 15 additional local blocks makes TokenDNA's head-minus-15 snapshot resolve to the deployment block. The local block hash differs from the canonical chain.

| Pool | Buy bps | Sell bps | Reference bps | Checked through |
|---|---:|---:|---:|---|
| TAXED_TOKEN / USDT V2 | 200 | 200 | 0 | Contract, CLI, HTTP |
| TAXED_TOKEN / WBNB V2 | 0 | 0 | 0 | Contract, CLI, HTTP |
| TAXED_TOKEN / CAKE V2 | 0 | 0 | 0 | Contract, CLI, HTTP |
| USDT / WBNB V2 | 0 | 0 | 0 | Contract, CLI, HTTP |
| CAKE / WBNB V2 | 0 | 0 | 0 | Contract, CLI, HTTP |
| TAXED_V3_TOKEN / WBNB V3 | 100 | 100 | 100 | Contract only |

All successful probes used 10,000 raw units and returned status code zero. The USDT and WBNB pairs for TAXED_TOKEN come from `test/TokenValidatorFork.t.sol`. Discovery also found a CAKE pair for TAXED_TOKEN. USDC, BUSD and FDUSD returned no pair for that token. The buy and sell spreads were both 200 bps. The two additional V2 controls use tokens from that file. A separate CAKE probe at 2^112 raw units returned `UNKNOWN` with no rates. A changed live fee or pool can cause a later run at a different height to fail these expectations.

## Pair discovery checks

The suite checks the existing token against a one-block window, then deploys three mock tokens on Anvil. It uses the middle address as input so the factory emits one event per indexed position. The forked PancakeSwap V2 factory creates two pools outside the default quote list. Each pool receives local token balances and a reserve sync.

At local block 139643697 the 12-block window returned both pools. The first measured 0% buy and sell. The second measured 2% buy and 3% sell. The suite repeats the comparison with both quotes configured and a one-block window, then through a loopback proxy that rejects eth_getLogs. Both fallback runs must measure both pools. Set E2E_EVENT_HTML to a writable file path to save the synthetic event report.


## PostgreSQL resume

Follow the [database setup](../../docs/indexer.md) and export TOKENDNA_DATABASE_URL before starting the suite. The optional test indexes only the synthetic factory interval in its own namespace, stops after one block, rejects an RPC failure without advancing, then resumes in three-block batches. It verifies indexed discovery with a one-block log window and no eth_getLogs access. This test does not download the entire mainnet history.

## Transfer failures

The suite uses Anvil with Cancun rules to avoid additional historical state reads by newer hardforks. Set E2E_FAILURE_DIR to an existing folder to save all five comparison reports. On BSC fork 139648329, the local mock token produced codes 5, 6, 7, [6, 7] and finally 0 after restoring transfers. The assertions compare CLI, API and card output. These controlled failure cases do not describe deployed token behavior.

## Interactive web mode

Run `python3 tests/e2e/bsc_fork.py --serve` with the prerequisites above. The script starts Anvil, deploys the validator locally and launches the Go web server at [TokenDNA](http://127.0.0.1:18761/). Leave the terminal open while checking tokens. Press Ctrl+C to stop both processes. Restart to select a fresh fork block.
