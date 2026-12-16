"""Local-only TokenValidator deployment and TokenDNA integration tests."""
import argparse
import ast
import json
import os
import socket
import sys
import subprocess as sp
import tempfile
import time
import uuid
from contextlib import contextmanager
from http.server import BaseHTTPRequestHandler, ThreadingHTTPServer
from threading import Thread
from pathlib import Path
from urllib.request import Request, urlopen

ROOT = Path(__file__).resolve().parents[2]
DETECTOR_PATH = "contracts/fee-detector"
OVERRIDE = os.getenv("FEE_DETECTOR_DIR")
DETECTOR = Path(OVERRIDE).resolve() if OVERRIDE else ROOT / DETECTOR_PATH
UPSTREAM = os.getenv("BSC_FORK_URL", "https://bsc-dataseed.bnbchain.org")
WBNB = "0xbb4cdb9cbd36b01bd1cbaebf2de08d9173bc095c"
USDT = "0x55d398326f99059ff775485246999027b3197955"
CAKE = "0x0e09fabb73bd3ade0a17ecc321fd13a19e81ce82"
TAXED = "0x3cb20d96e866d128bc469a6e66505d46d7f9baba"
CONFIG = "(0xcA143Ce32Fe78f1f7019d7d551a6402fC5350c73,0x28e2Ea090877bF75740558f6BFB36A5ffeE9e9dF,0x7A4a5c919aE2541AeD11041A1AEeE68f1287f95b,6,0x238a358808379702088667322f80aC48bAd5e6c4,0xa0FfB9c1CE1Fe56963B0321B32E7A0302114058b)"
AMOUNT = "10000"


def check(ok, detail):
    if not ok:
        raise RuntimeError(detail)


def output(*args, **kwargs):
    return sp.check_output(args, text=True, **kwargs).strip()


@contextmanager
def running(*args, **kwargs):
    proc = sp.Popen(args, **kwargs)
    try:
        yield proc
    finally:
        proc.terminate()
        try:
            proc.wait(timeout=5)
        except sp.TimeoutExpired:
            proc.kill()
            proc.wait()


def free_port():
    with socket.socket() as s:
        s.bind(("127.0.0.1", 0))
        return s.getsockname()[1]


def ready(proc, port):
    for _ in range(300):
        check(proc.poll() is None, "local process stopped")
        try:
            with socket.create_connection(("127.0.0.1", port), timeout=1):
                return
        except OSError:
            time.sleep(0.1)
    raise RuntimeError("local server did not start")


def rpc(port, method, params):
    # This helper accepts only a loopback port, never an upstream URL.
    req = Request(f"http://127.0.0.1:{port}", json.dumps(dict(
        jsonrpc="2.0", id=1, method=method, params=params)).encode(),
        {"Content-Type": "application/json"})
    with urlopen(req, timeout=90) as res:
        body = json.load(res)
    check("result" in body, (method, body.get("error")))
    return body["result"]


def deploy(port, bytecode):
    check("anvil" in rpc(port, "web3_clientVersion", []).lower(), "expected local Anvil")
    check(rpc(port, "eth_chainId", []) == "0x38", "expected chain 56")
    sender = rpc(port, "eth_accounts", [])[0]
    receipt = local_tx(port, sender, bytecode)
    validator = receipt["contractAddress"]
    block = receipt["blockNumber"]
    rpc(port, "anvil_mine", ["0xf"])
    check(rpc(port, "eth_getCode", [validator, block]) != "0x", "missing local code")
    print("Local deployment", validator, "at", int(block, 16), flush=True,file=sys.stderr)
    return validator, block


def local_tx(port, sender, data, to=None):
    tx_input = {"from": sender, "data": data, "gas": hex(8000000)}
    if to:
        tx_input["to"] = to
    tx = rpc(port, "eth_sendTransaction", [tx_input])
    for _ in range(100):
        receipt = rpc(port, "eth_getTransactionReceipt", [tx])
        if receipt:
            break
        time.sleep(0.1)
    check(receipt and receipt["status"] == "0x1", receipt)
    return receipt


@contextmanager
def without_logs(port):
    """Forward reads to the fork while simulating a provider without eth_getLogs."""
    class Handler(BaseHTTPRequestHandler):
        def do_POST(self):
            req = json.loads(self.rfile.read(int(self.headers["Content-Length"])))
            reply = {"jsonrpc": "2.0", "id": req["id"]}
            if req["method"] in {"eth_chainId", "eth_blockNumber", "eth_getBlockByNumber",
                                 "eth_getCode", "eth_call"}:
                reply["result"] = rpc(port, req["method"], req["params"])
            else:
                reply["error"] = {"code": -32601, "message": "method unavailable"}
            self.send_response(200)
            self.end_headers()
            self.wfile.write(json.dumps(reply).encode())

        def log_message(self, *args):
            pass

    with ThreadingHTTPServer(("127.0.0.1", 0), Handler) as server:
        thread = Thread(target=server.serve_forever)
        thread.start()
        try:
            yield f"http://127.0.0.1:{server.server_port}"
        finally:
            server.shutdown()
            thread.join()


def event_suite(binary, port, env):
    """Exercise both indexed positions using the actual PancakeSwap factory on Anvil."""
    factory = "0xca143ce32fe78f1f7019d7d551a6402fc5350c73"
    sender = rpc(port, "eth_accounts", [])[0]
    sp.run(["forge", "build", "--offline", "test/mocks/MockFeeOnTransferToken.sol"],
           cwd=DETECTOR, check=True, stdout=sys.stderr)
    artifact = DETECTOR / "out/MockFeeOnTransferToken.sol/MockFeeOnTransferToken.json"
    code = json.loads(artifact.read_text())["bytecode"]["object"]
    symbols = {}
    for symbol in ("ALPHA", "BETA", "GAMMA"):
        args = output("cast", "abi-encode", "f(string,string,uint256,uint256,uint256)",
                      "Demo " + symbol.title(), symbol, "0", "0", "0")
        address = local_tx(port, sender, code + args[2:])["contractAddress"]
        symbols[address] = symbol
    low, token, high = sorted(symbols)

    def send(to, signature, *params):
        data = output("cast", "calldata", signature, *map(str, params))
        return local_tx(port, sender, data, to)

    expected = {}
    for quote, buy, sell in [(low, 0, 0), (high, 200, 300)]:
        receipt = send(factory, "createPair(address,address)", token, quote)
        event = next(log for log in receipt["logs"] if log["address"].lower() == factory)
        pair = "0x" + event["data"][26:66]
        expected[quote] = (pair, int(receipt["blockNumber"], 16), buy, sell)
        for asset in (token, quote):
            send(asset, "mint(address,uint256)", pair, 10**18)
        send(pair, "sync()")
        send(token, "setPoolWithFees(address,uint256,uint256)", pair, buy, sell)
    rpc(port, "anvil_mine", ["0xf"])
    # Restrict the event range to locally mined blocks.
    local = dict(env, BSC_LOG_BLOCKS="12")
    snapshot = json.loads(output(binary, "compare", token, env=local))["Snapshot"]
    check(snapshot["Symbol"] == symbols[token] and snapshot["Decimals"] == 18, snapshot)
    check(snapshot["Name"] == "Demo " + symbols[token].title(), snapshot)
    result = snapshot["Comparison"]
    print("Fork event discovery", result["Discovery"], result.get("Spread"), flush=True)
    check(result["Discovery"]["Found"] == 2 and result["Discovery"]["Status"] == "WINDOW_SCANNED", result)
    check(result["Verified"] == result["Measured"] == 2 and result["Status"] == "DIFFERENT", result)
    rows = {row["Quote"]: row for row in result["Pairs"] if row["Source"] == "PairCreated"}
    for quote, (pair, height, buy, sell) in expected.items():
        row = rows[quote]
        check(row["Symbol"] == symbols[quote], row)
        check(row["Event"]["Block"] == height and row["Pair"] == pair, row)
        check(row["Fees"]["Rates"] == {"BuyBPS": buy, "SellBPS": sell, "ReferenceBPS": 0}, row)
    if os.getenv("E2E_EVENT_HTML"):
        html = output(binary, "-html", "compare", token, env=local)
        check("PairCreated" in html and "3.00%" in html, "missing event evidence")
        Path(os.environ["E2E_EVENT_HTML"]).write_text(html)
    # Older pairs outside a one-block window remain available via getPair.
    fallback = dict(local, BSC_LOG_BLOCKS="1", BSC_EXTRA_QUOTES=low + "," + high)
    result = json.loads(output(binary, "compare", token, env=fallback))["Snapshot"]["Comparison"]
    check(result["Discovery"]["Found"] == 0 and result["Measured"] == 2, result)
    check(all(row["Source"] == "getPair" for row in result["Pairs"]), result)
    with without_logs(port) as proxy:
        blocked = dict(fallback, BSC_RPC_URL=proxy, BSC_LOG_BLOCKS="12")
        degraded = json.loads(output(binary, "compare", token, env=blocked))["Snapshot"]["Comparison"]
        check(degraded["Discovery"]["Status"] == "UNAVAILABLE", degraded)
        check(degraded["Measured"] == 2 and degraded["Spread"] == result["Spread"], degraded)
    print("Both indexed positions, empty window and disabled-log fallback passed", flush=True)


    if os.getenv("TOKENDNA_DATABASE_URL"):
        index_suite(binary, port, local, token, expected)
    transfer_suite(binary, port, fallback, token, high, expected[high][0], factory, send)


def transfer_suite(binary, port, env, token, quote, pair, reference, send):
    validator = env["BSC_TOKEN_VALIDATOR"]
    cases = [
        ("buy", {validator}, [5], [None, None, None], ["Failed", "—", "—"]),
        ("sell", {pair}, [6], [200, None, 0], ["2.00%", "Failed", "0.00%"]),
        ("reference", {reference}, [7], [200, 300, None], ["2.00%", "3.00%", "Failed"]),
        ("both", {pair, reference}, [6, 7], [200, None, None], ["2.00%", "Failed", "Failed"]),
        ("recovered", set(), [0], [200, 300, 0], ["2.00%", "3.00%", "0.00%"]),
    ]
    previous = set()
    with running(binary, "serve", env=env) as api:
        ready(api, 18761)
        for label, blocked, codes, expected, labels in cases:
            for recipient in sorted(previous ^ blocked):
                send(token, "setBlocked(address,bool)", recipient, str(recipient in blocked).lower())
            previous = blocked
            rpc(port, "anvil_mine", ["0xf"])
            result = json.loads(output(binary, "compare", token, env=env))["Snapshot"]["Comparison"]
            fee = next(r["Fees"] for r in result["Pairs"] if r["Pair"] == pair)
            check(fee["Codes"] == codes, (label, fee))
            if blocked:
                check(fee["Status"] == "TRANSFER_FAILED" and "Rates" not in fee, fee)
                check("Spread" not in result and result["Measured"] == int(label == "sell"), result)
            rates = fee["Partial" if blocked else "Rates"]
            check([rates[k] for k in ("BuyBPS", "SellBPS", "ReferenceBPS")] == expected, fee)
            url = f"http://127.0.0.1:18761/v1/bsc/{token}?quote={quote}&amount={AMOUNT}"
            with urlopen(url, timeout=30) as response:
                check(json.load(response)["Snapshot"]["Fees"] == fee, "API mismatch")
            with urlopen(url + "&format=html", timeout=30) as response:
                html = response.read().decode()
            import re
            check(re.findall(r'<b(?: class="failed")?>([^<]+)</b>', html) == labels, label)
            if os.getenv("E2E_FAILURE_DIR"):
                report = output(binary, "-html", "compare", token, env=env)
                Path(os.environ["E2E_FAILURE_DIR"], "transfer-" + label + ".html").write_text(report)
            print("Transfer test", label, codes, labels, "passed", flush=True)


def index_suite(binary, port, local, token, expected):
    first = min(entry[1] for entry in expected.values())
    end = int(rpc(port, "eth_blockNumber", []), 16) - 15
    env = dict(local, TOKENDNA_DATABASE_URL=os.environ["TOKENDNA_DATABASE_URL"],
               TOKENDNA_INDEX_NAMESPACE="anvil-" + uuid.uuid4().hex, BSC_LOG_BLOCKS="1")
    env.pop("BSC_LOG_RPC_URL", None)
    sp.run([binary, "backfill", "-from", str(first), "-to", str(first)], env=env, check=True)
    # A refused range must not advance the checkpoint.
    with without_logs(port) as proxy:
        failed = sp.run([binary, "backfill"], env=dict(env, BSC_LOG_RPC_URL=proxy),
                        capture_output=True, text=True)
        check(failed.returncode and f"resume at {first+1}" in failed.stderr, failed.stderr)
    resumed = sp.run([binary, "backfill", "-chunk", "3"], env=env,
                     capture_output=True, text=True, check=True)
    check(f"next={first+1} " in resumed.stderr, resumed.stderr)
    again = sp.run([binary, "backfill"], env=env, capture_output=True, text=True, check=True)
    check(f"next={end+1} " in again.stderr and "committed=" not in again.stderr, again.stderr)
    with without_logs(port) as proxy:
        offline = dict(env, BSC_RPC_URL=proxy)
        result = json.loads(output(binary, "compare", token, env=offline))["Snapshot"]["Comparison"]
        check(result["Discovery"]["Status"] == "INDEX_COVERED", result)
        check(result["Index"]["Through"] == end and result["Index"]["First"] == first, result)
        found = {r["Quote"]: r["Pair"] for r in result["Pairs"] if r["Source"] == "PostgreSQL"}
        check(found == {q: v[0] for q, v in expected.items()}, result)
        check(result["Measured"] == 2 and result["Spread"]["SellBPS"] == 300, result)
        if os.getenv("E2E_INDEX_HTML"):
            Path(os.environ["E2E_INDEX_HTML"]).write_text(output(binary, "-html", "compare", token, env=offline))
    print("PostgreSQL resume, failed batch, no-op rerun and indexed discovery passed", result["Index"])


def measure(port, validator, block, method, token, pool):
    sig = method + "(address,address,uint256)"
    data = output("cast", "calldata", sig, token, pool, AMOUNT)
    raw = rpc(port, "eth_call", [dict(to=validator, data=data), block])
    decoded = output("cast", "abi-decode", sig+"((uint256,uint256,uint256,uint8[]))", raw)
    buy, sell, ref, codes = ast.literal_eval(decoded)
    check(codes == [0], decoded)
    return [buy, sell, ref]


def suite(binary, port, validator, block):
    env = dict(os.environ, BSC_RPC_URL=f"http://127.0.0.1:{port}", BSC_TOKEN_VALIDATOR=validator)
    env.pop("BSC_EXTRA_QUOTES", None)
    env.pop("TOKENDNA_DATABASE_URL", None)
    env["BSC_LOG_BLOCKS"] = "1"
    cases = [
        ("TAXED/USDT", TAXED, USDT, "0x1eb23c1f06856d57bc769520cf12e9a21cb65140", [200,200,0]),
        ("TAXED/WBNB", TAXED, WBNB, "0x1e6063857722f81fd8967f119881f7be3475a428", [0,0,0]),
        ("TAXED/CAKE", TAXED, CAKE, "0x276d2c4441d8f71b88b0fbb9014c7790e332a0ae", [0,0,0]),
        ("USDT/WBNB", USDT, WBNB, "0x16b9a82891338f9ba80e2d6970fdda79d1eb0dae", [0,0,0]),
        ("CAKE/WBNB", CAKE, WBNB, "0x0ed7e52944161450477ee417de9cd3a859b14fd0", [0,0,0]),
    ]
    with running(binary, "serve", env=env) as api:
        ready(api, 18761)
        # Start with just a token, before any direct probe has warmed storage.
        observed = json.loads(output(binary, "compare", TAXED, env=env))["Snapshot"]
        print("Comparison", json.dumps(observed["Comparison"]), flush=True)
        check(observed["Block"] == block, observed)
        comparison = observed["Comparison"]
        check(comparison["Amount"] == AMOUNT and comparison["Status"] == "DIFFERENT", comparison)
        check(comparison["Spread"] == {"BuyBPS": 200, "SellBPS": 200, "ReferenceBPS": 0}, comparison)
        rows = {r["Quote"]: r for r in comparison["Pairs"]}
        check(len(rows) == 6 and comparison["Unknown"] == 0, comparison)
        for _, _, quote, pair, expected in cases[:3]:
            row = rows[quote]
            check(row["Pair"] == pair and row["PairStatus"] == "VERIFIED", row)
            check([row["Fees"]["Rates"][k] for k in ("BuyBPS","SellBPS","ReferenceBPS")] == expected, row)
        endpoint = f"http://127.0.0.1:18761/v1/bsc/{TAXED}/compare"
        with urlopen(endpoint, timeout=125) as response:
            check(json.load(response)["Snapshot"] == observed, "comparison API disagrees with CLI")
        with urlopen(endpoint + "?format=html", timeout=125) as response:
            html = response.read().decode()
            check("DIFFERENT" in html and "2.00%" in html and "0.00%" in html, "missing fee table")
        print("Multi-pair CLI + HTTP + HTML passed", flush=True)
        for name, token, quote, pair, expected in cases:
            direct = measure(port, validator, block, "validateV2ByPool", token, pair)
            print(name, "direct", direct, flush=True)
            check(direct == expected, (name, direct, expected))
            cli = json.loads(output(binary, "-amount", AMOUNT, "-quote", quote, "bsc", token, env=env))
            with urlopen(f"http://127.0.0.1:18761/v1/bsc/{token}?quote={quote}&amount={AMOUNT}", timeout=30) as response:
                api_result = json.load(response)
            for result in [cli, api_result]:
                s = result["Snapshot"]
                check(s["Block"] == block and s["Pair"] == pair and s["PairStatus"] == "VERIFIED", s)
                f = s["Fees"]
                check(f["Validator"] == validator and f["Amount"] == AMOUNT and f["Status"] == "MEASURED" and f["Codes"] == [0], f)
                check([f["Rates"][k] for k in ("BuyBPS","SellBPS","ReferenceBPS")] == direct, f)
                check(result["Fingerprint"] == "????????", result["Fingerprint"])
            check(cli["Snapshot"]["BlockHash"] == api_result["Snapshot"]["BlockHash"], "block mismatch")
            print(name, "CLI + HTTP passed", flush=True)
        # The pair cannot lend more than its balance. A failed probe must
        # never be displayed as a successful 0% measurement.
        excessive = str(2**112)
        with urlopen(f"http://127.0.0.1:18761/v1/bsc/{CAKE}?amount={excessive}", timeout=30) as res:
            failed = json.load(res)["Snapshot"]["Fees"]
        check(failed["Status"] == "UNKNOWN" and "Rates" not in failed, failed)
        print("Excessive amount", failed, flush=True)
    direct = measure(port,validator,block,"validateV3ByPool","0x3ade350e05f631f946b6d2b1a2deaaf95dcb243a","0x18b9a211b6bb1ed6b0f1da36d0cbe2a2201b9a25")
    check(direct == [100,100,100], direct)
    print("V3 contract only", direct)
    event_suite(binary, port, env)


def prepare_detector():
    required = ("src/TokenValidator.sol", "lib/solmate/src/tokens/ERC20.sol")
    if not OVERRIDE:
        update = ["git", "submodule", "update", "--init", "--recursive", "--", DETECTOR_PATH]
        if not (ROOT / ".git").exists():
            raise SystemExit("Use a Git clone of TokenDNA or set FEE_DETECTOR_DIR to an initialized checkout.")
        if not all((DETECTOR / path).is_file() for path in required):
            sp.run(update, check=True, stdout=sys.stderr)
        status = sp.check_output(["git", "submodule", "status", "--recursive", "--", DETECTOR_PATH], text=True)
        if not status or any(line.startswith(("+", "-", "U")) for line in status.splitlines()):
            raise SystemExit("Detector dependency mismatch. Review local changes, then run: " + " ".join(update))
    for path in required:
        if not (DETECTOR / path).is_file():
            raise SystemExit(f"Missing {DETECTOR / path}. Check FEE_DETECTOR_DIR and initialize its submodules.")


def main():
    parser = argparse.ArgumentParser()
    parser.add_argument("--serve", action="store_true", help="serve the local fee checker with Anvil")
    parser.add_argument("--compare", metavar="TOKEN", help="compare one token on a disposable fork")
    parser.add_argument("--amount", default=AMOUNT, help="raw units for --compare")
    parser.add_argument("--html", action="store_true", help="emit an HTML comparison")
    options = parser.parse_args()
    os.chdir(ROOT)
    prepare_detector()
    sp.run(["forge","build","--offline","src/TokenValidator.sol"], cwd=DETECTOR, check=True, stdout=sys.stderr)
    artifact = json.loads((DETECTOR / "out/TokenValidator.sol/TokenValidator.json").read_text())
    args = output("cast","abi-encode","f((address,address,address,uint256,address,address))",CONFIG)
    bytecode = artifact["bytecode"]["object"] + args[2:]
    port = free_port()
    with tempfile.TemporaryDirectory() as temp:
        binary = str(Path(temp) / "token-dna")
        sp.run(["go","build","-o",binary,"."], check=True)
        height = os.getenv("BSC_FORK_BLOCK") or str(int(output("cast","block-number","--rpc-url",UPSTREAM))-15)
        print("BSC fork",height,flush=True,file=sys.stderr)
        with running("anvil","--hardfork","cancun","--silent","--host","127.0.0.1","--port",str(port),
                     "--fork-url",UPSTREAM,"--fork-block-number",height,"--accounts","1",stdout=sp.DEVNULL) as proc:
            ready(proc,port)
            validator, block = deploy(port, bytecode)
            if options.serve:
                env = dict(os.environ, BSC_RPC_URL=f"http://127.0.0.1:{port}", BSC_TOKEN_VALIDATOR=validator,
                           TOKENDNA_FORK_BLOCK=str(height))
                with running(binary, "serve", env=env) as web:
                    ready(web, 18761)
                    print("TokenDNA http://127.0.0.1:18761", flush=True)
                    web.wait()
            elif options.compare:
                flags = ["-html"] if options.html else []
                env = dict(os.environ, BSC_RPC_URL=f"http://127.0.0.1:{port}", BSC_TOKEN_VALIDATOR=validator)
                sp.run([binary, *flags, "-amount", options.amount, "compare", options.compare], env=env, check=True)
            else:
                suite(binary, port, validator, block)


if __name__ == "__main__":
    main()
