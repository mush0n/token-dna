"""Local-only TokenValidator deployment and TokenDNA integration tests."""
import ast
import json
import os
import socket
import subprocess as sp
import tempfile
import time
from contextlib import contextmanager
from pathlib import Path
from urllib.request import Request, urlopen

ROOT = Path(__file__).resolve().parents[2]
DETECTOR = Path(os.getenv("FEE_DETECTOR_DIR", ROOT.parent / "erc20-fee-on-transfer-detector")).resolve()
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
    tx = rpc(port, "eth_sendTransaction", [{"from": sender, "data": bytecode, "gas": hex(8000000)}])
    for _ in range(100):
        receipt = rpc(port, "eth_getTransactionReceipt", [tx])
        if receipt:
            break
        time.sleep(0.1)
    check(receipt and receipt["status"] == "0x1", receipt)
    validator = receipt["contractAddress"]
    block = receipt["blockNumber"]
    rpc(port, "anvil_mine", ["0xf"])
    check(rpc(port, "eth_getCode", [validator, block]) != "0x", "missing local code")
    print("Local deployment", validator, "at", int(block, 16), flush=True)
    return validator, block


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
    cases = [
        ("TAXED/USDT", TAXED, USDT, "0x1eb23c1f06856d57bc769520cf12e9a21cb65140", [200,200,0]),
        ("TAXED/WBNB", TAXED, WBNB, "0x1e6063857722f81fd8967f119881f7be3475a428", [0,0,0]),
        ("USDT/WBNB", USDT, WBNB, "0x16b9a82891338f9ba80e2d6970fdda79d1eb0dae", [0,0,0]),
        ("CAKE/WBNB", CAKE, WBNB, "0x0ed7e52944161450477ee417de9cd3a859b14fd0", [0,0,0]),
    ]
    with running(binary, "serve", env=env) as api:
        ready(api, 18761)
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


def main():
    os.chdir(ROOT)
    sp.run(["forge","build","--offline","src/TokenValidator.sol"], cwd=DETECTOR, check=True)
    artifact = json.loads((DETECTOR / "out/TokenValidator.sol/TokenValidator.json").read_text())
    args = output("cast","abi-encode","f((address,address,address,uint256,address,address))",CONFIG)
    bytecode = artifact["bytecode"]["object"] + args[2:]
    port = free_port()
    with tempfile.TemporaryDirectory() as temp:
        binary = str(Path(temp) / "token-dna")
        sp.run(["go","build","-o",binary,"."], check=True)
        height = os.getenv("BSC_FORK_BLOCK") or str(int(output("cast","block-number","--rpc-url",UPSTREAM))-15)
        print("BSC fork",height,flush=True)
        with running("anvil","--silent","--host","127.0.0.1","--port",str(port),
                     "--fork-url",UPSTREAM,"--fork-block-number",height,"--accounts","1",stdout=sp.DEVNULL) as proc:
            ready(proc,port)
            suite(binary,port,*deploy(port,bytecode))


if __name__ == "__main__":
    main()
