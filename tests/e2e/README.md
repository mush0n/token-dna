# Local BSC fork integration test

From the TokenDNA root, run the following command with Go, Python 3.9+, Anvil, Forge, Cast and a cached Solidity 0.8.18 compiler. The Fee Detector checkout needs initialized submodules. Its default location is `../erc20-fee-on-transfer-detector`. Override it with `FEE_DETECTOR_DIR`.

```sh
python3 tests/e2e/bsc_fork.py
```

The test starts a private Anvil process on a temporary loopback port and TokenDNA on 127.0.0.1:18761. Leave the API port free. Both processes stop on exit. The script compiles the local validator offline, uses the BSC constructor configuration and submits contract creation only to the local Anvil account. No wallet or deployed validator is required.

The default upstream is the public BNB Chain RPC. Use `BSC_FORK_URL` for a different read provider and `BSC_FORK_BLOCK` for a fixed height. A historical height may require archive access. Anvil fetches storage lazily. Direct contract calls run first to warm the fork cache before the CLI and HTTP checks. This suite does not benchmark cold RPC latency. The collector also queries Sourcify for metadata.

## Recorded run

Fee Detector commit `826c28d`, BSC fork block `139641248`, local deployment block `139641249`. Mining 15 additional local blocks makes TokenDNA's head-minus-15 snapshot resolve to the deployment block. The local block hash differs from the canonical chain.

| Pool | Buy bps | Sell bps | Reference bps | Checked through |
|---|---:|---:|---:|---|
| TAXED_TOKEN / USDT V2 | 200 | 200 | 0 | Contract, CLI, HTTP |
| TAXED_TOKEN / WBNB V2 | 0 | 0 | 0 | Contract, CLI, HTTP |
| USDT / WBNB V2 | 0 | 0 | 0 | Contract, CLI, HTTP |
| CAKE / WBNB V2 | 0 | 0 | 0 | Contract, CLI, HTTP |
| TAXED_V3_TOKEN / WBNB V3 | 100 | 100 | 100 | Contract only |

All successful probes used 10,000 raw units and returned status code zero. The taxed pairs come from `test/TokenValidatorFork.t.sol`. The two additional V2 controls use tokens from that file. A separate CAKE probe at 2^112 raw units returned `UNKNOWN` with no rates. A changed live fee or pool can cause a later run at a different height to fail these expectations.
