"""Python load driver for the webrpc Timeline service: the generated AsyncTimelineClient over httpx."""

from __future__ import annotations

import argparse
import asyncio
import json
import multiprocessing as mp
import resource
import ssl
import sys
import time
import traceback
from collections import Counter
from pathlib import Path
from queue import Empty

import httpx
import uvloop

from timeline_gen import AsyncTimelineClient, HTTPRequest, HTTPResponse, TimelineRequest

ROOT = Path(__file__).resolve().parents[2]
REQUEST_FIXTURE = ROOT / "web" / "fixture" / "request.json"
READY_TIMEOUT_S = 60
# Cleartext HTTP only: an empty TLS context loads no CA bundle, and https fails closed.
CLEARTEXT_TLS = ssl.SSLContext(ssl.PROTOCOL_TLS_CLIENT)


def bucket(us: int) -> int:
    # Two significant digits: 1234 -> 1200, and everything under 100 stays exact.
    if us < 100:
        return us
    scale = 10 ** (len(str(us)) - 2)
    return us // scale * scale


def cpu_seconds() -> float:
    ru = resource.getrusage(resource.RUSAGE_SELF)
    return ru.ru_utime + ru.ru_stime


def split(total: int, parts: int) -> list[int]:
    base, extra = divmod(total, parts)
    return [base + (1 if i < extra else 0) for i in range(parts)]


def httpx_transport(http: httpx.AsyncClient):
    async def send(req: HTTPRequest) -> HTTPResponse:
        r = await http.request(req.method, req.url, headers=dict(req.headers), content=req.body)
        return HTTPResponse(r.status_code, dict(r.headers), r.content)

    return send


async def worker(client: AsyncTimelineClient, req: TimelineRequest, stop_at: float, meas: tuple[float, float], out: dict) -> None:
    meas_start, meas_end = meas
    while time.monotonic() < stop_at:
        begin = time.monotonic()
        try:
            await client.get_timeline(req)
            failed = False
        except Exception:
            failed = True
        done = time.monotonic()
        if not meas_start <= done < meas_end:
            continue
        out["requests"] += 1
        if failed:
            out["errors"] += 1
        else:
            out["hist"][bucket(int((done - begin) * 1e6))] += 1


async def drive(args: argparse.Namespace, workers: int, conns: int, ready, go, t0_val) -> dict:
    req = TimelineRequest.from_dict(json.loads(REQUEST_FIXTURE.read_bytes()))
    limits = httpx.Limits(max_connections=conns, max_keepalive_connections=conns)
    async with httpx.AsyncClient(limits=limits, timeout=30.0, verify=CLEARTEXT_TLS, headers={"Accept-Encoding": "identity"}) as http:
        client = AsyncTimelineClient(args.url, transport=httpx_transport(http))
        ready.wait(READY_TIMEOUT_S)
        go.wait(READY_TIMEOUT_S)
        t0 = t0_val.value
        warm_s = args.warmup_ms / 1000
        meas = (t0 + warm_s, t0 + warm_s + args.duration_ms / 1000)
        await asyncio.sleep(max(0.0, t0 - time.monotonic()))
        out = {"requests": 0, "errors": 0, "hist": Counter(), "cpu_s": 0.0}

        async def sample_cpu() -> None:
            await asyncio.sleep(max(0.0, meas[0] - time.monotonic()))
            cpu0 = cpu_seconds()
            await asyncio.sleep(max(0.0, meas[1] - time.monotonic()))
            out["cpu_s"] = cpu_seconds() - cpu0

        await asyncio.gather(sample_cpu(), *(worker(client, req, meas[1], meas, out) for _ in range(workers)))
        return out


def child_main(index, args, workers, conns, ready, go, t0_val, results) -> None:
    try:
        with asyncio.Runner(loop_factory=uvloop.new_event_loop) as runner:
            out = runner.run(drive(args, workers, conns, ready, go, t0_val))
        results.put({"requests": out["requests"], "errors": out["errors"], "hist": dict(out["hist"]), "cpu_s": out["cpu_s"]})
    except Exception as err:
        traceback.print_exc()
        results.put({"error": f"driver process {index}: {err!r}"})


def parse_args(argv: list[str]) -> argparse.Namespace:
    p = argparse.ArgumentParser(description="webrpc Timeline load driver (Python)")
    p.add_argument("--url", required=True, help="server base URL, e.g. http://127.0.0.1:4270")
    p.add_argument("--workers", type=int, required=True, help="calls in flight (W)")
    p.add_argument("--conns", type=int, required=True, help="HTTP connections (C)")
    p.add_argument("--procs", type=int, required=True, help="driver processes (N)")
    p.add_argument("--warmup-ms", type=int, required=True)
    p.add_argument("--duration-ms", type=int, required=True)
    args = p.parse_args(argv)
    if args.procs < 1 or args.workers < 1 or args.conns < 1:
        p.error("need procs, workers and conns >= 1")
    # Fewer calls in flight than processes: run one process per call.
    args.procs = min(args.procs, args.workers, args.conns)
    if args.warmup_ms < 0 or args.duration_ms <= 0:
        p.error("need warmup-ms >= 0 and duration-ms > 0")
    return args


def main(argv: list[str]) -> int:
    args = parse_args(argv)
    ctx = mp.get_context("spawn")
    ready = ctx.Barrier(args.procs + 1)
    go = ctx.Event()
    t0_val = ctx.Value("d", 0.0)
    results = ctx.Queue()

    workers_per = split(args.workers, args.procs)
    conns_per = split(args.conns, args.procs)
    procs = [
        ctx.Process(target=child_main, args=(i, args, workers_per[i], conns_per[i], ready, go, t0_val, results))
        for i in range(args.procs)
    ]
    for proc in procs:
        proc.start()

    def fail(message: str) -> int:
        for proc in procs:
            proc.kill()
        print(message, file=sys.stderr, flush=True)
        return 1

    try:
        ready.wait(READY_TIMEOUT_S)
    except Exception:
        for _ in procs:
            try:
                res = results.get(timeout=1)
            except Empty:
                break
            if "error" in res:
                return fail(res["error"])
        return fail("driver processes did not become ready")
    print("ready", flush=True)

    t0 = time.monotonic() + 0.2
    t0_val.value = t0
    go.set()
    time.sleep(max(0.0, t0 + args.warmup_ms / 1000 - time.monotonic()))
    cpu0 = cpu_seconds()
    print("start", flush=True)
    time.sleep(max(0.0, t0 + (args.warmup_ms + args.duration_ms) / 1000 - time.monotonic()))
    parent_cpu_s = cpu_seconds() - cpu0
    print("end", flush=True)

    merged = {"requests": 0, "errors": 0, "hist": Counter(), "cpu_s": parent_cpu_s}
    for _ in procs:
        try:
            res = results.get(timeout=args.duration_ms / 1000 + 60)
        except Empty:
            return fail("a driver process did not report results")
        if "error" in res:
            return fail(res["error"])
        merged["requests"] += res["requests"]
        merged["errors"] += res["errors"]
        merged["cpu_s"] += res["cpu_s"]
        merged["hist"].update({int(k): v for k, v in res["hist"].items()})
    for proc in procs:
        proc.join()

    print(json.dumps({
        "requests": merged["requests"],
        "errors": merged["errors"],
        "elapsed_s": args.duration_ms / 1000,
        "cpu_s": round(merged["cpu_s"], 3),
        "hist": {str(k): v for k, v in sorted(merged["hist"].items())},
    }), flush=True)
    return 0


if __name__ == "__main__":
    sys.exit(main(sys.argv[1:]))
