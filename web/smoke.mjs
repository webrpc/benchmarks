// Smoke check: every contender page against its server, on both transports, in headless Chromium.
// Usage: node web/smoke.mjs [--base <envoy origin>] [contender ...]   (run `pnpm -C web build` and `go build -o bin/ ./servers/...` first)
//
// Per contender and transport it asserts: cross-origin isolation, the decoded response equals the fixture,
// no errors or timeouts, the open-loop run kept >= 95% of its target rate, and the RPC request itself
// (found by URL, not the page's first request) used the expected protocol and gzip.
import { spawn } from "node:child_process";
import { deepStrictEqual } from "node:assert/strict";
import { existsSync } from "node:fs";
import { dirname, resolve } from "node:path";
import { fileURLToPath } from "node:url";
import { chromium } from "playwright";

const root = resolve(dirname(fileURLToPath(import.meta.url)), "..");

// Contender -> server binary and the RPC URL path of its API.
const rpc = (bin, path) => ({ bin, path });
const contenders = {
  "webrpc-jsonv1": rpc("webrpc-jsonv1", "/rpc/Timeline/GetTimeline"),
  "webrpc-jsonv2": rpc("webrpc-jsonv2", "/rpc/Timeline/GetTimeline"),
  "webrpc-sonic": rpc("webrpc-sonic", "/rpc/Timeline/GetTimeline"),
  rest: rpc("rest", "/v1/timeline"),
  "grpc-gateway": rpc("grpc-gateway", "/v1/timeline"),
  "connect-json": rpc("connect", "/timeline.v1.Timeline/GetTimeline"),
  "connect-proto": rpc("connect", "/timeline.v1.Timeline/GetTimeline"),
  "connect-grpcweb": rpc("connect", "/timeline.v1.Timeline/GetTimeline"),
  "twirp-json": rpc("twirp", "/twirp/timeline.v1.Timeline/GetTimeline"),
  "twirp-proto": rpc("twirp", "/twirp/timeline.v1.Timeline/GetTimeline"),
};
// grpc-web needs Envoy's grpc_web filter on the page's own origin. Envoy serves /bench/ on 18080 (http1) and
// 18443 (h2tls); pass one of them as --base to check grpc-web against it. Without --base it is skipped.
const envoyPath = "/timeline.v1.Timeline/GetTimeline";
const args = process.argv.slice(2);
const baseAt = args.indexOf("--base");
const base = baseAt >= 0 ? args.splice(baseAt, 2)[1]?.replace(/\/$/, "") : undefined;
if (baseAt >= 0 && !base) throw new Error("--base needs an origin, e.g. http://127.0.0.1:18080");
const skipped = base ? {} : { "grpc-web": "needs --base <envoy origin> (Envoy same-origin path)" };

const transports = ["http1", "h2tls"];
const only = args;
const names = Object.keys(contenders).filter((n) => !only.length || only.includes(n));
const skipNames = Object.keys(skipped).filter((n) => !only.length || only.includes(n));
// With --base, grpc-web runs once against Envoy, whose transport follows the origin's scheme.
const external = base && (!only.length || only.includes("grpc-web")) ? [{ name: "grpc-web", transport: base.startsWith("https") ? "h2tls" : "http1" }] : [];

const CONCURRENCY = 6; // Chromium's HTTP/1.1 per-host connection limit
const TARGET_RATE = 200;

let nextPort = 18700;
const sleep = (ms) => new Promise((r) => setTimeout(r, ms));

async function start(bin, transport) {
  const port = nextPort++;
  const proc = spawn(
    resolve(root, "bin", bin),
    ["-addr", `127.0.0.1:${port}`, "-transport", transport, "-static", resolve(root, "web/dist"), "-gzip",
     "-cert", resolve(root, "certs/cert.pem"), "-key", resolve(root, "certs/key.pem")],
    { cwd: root, stdio: "ignore" },
  );
  return { proc, origin: `${transport === "h2tls" ? "https" : "http"}://127.0.0.1:${port}` };
}

// Readiness is polled with a browser page: node's fetch rejects the self-signed certificate.
async function waitReady(ctx, origin) {
  const page = await ctx.newPage();
  try {
    for (let i = 0; i < 100; i++) {
      try {
        if ((await page.goto(`${origin}/bench/bench.html`))?.ok()) return;
      } catch {}
      await sleep(100);
    }
    throw new Error(`server at ${origin} did not become ready`);
  } finally {
    await page.close();
  }
}

const pct = (a, p) => {
  const s = [...a].sort((x, y) => x - y);
  return s.length ? s[Math.min(s.length - 1, Math.floor((p / 100) * s.length))] : NaN;
};

const browser = await chromium.launch();
const rows = [];
let failed = 0;

const jobs = [...transports.flatMap((transport) => names.map((name) => ({ name, transport }))), ...external];
{
  for (const { name, transport } of jobs) {
    const row = { name, transport };
    rows.push(row);
    const isExternal = external.some((e) => e.name === name && e.transport === transport && name === "grpc-web");
    const path = isExternal ? envoyPath : contenders[name].path;
    const { proc, origin } = isExternal ? { proc: { kill() {} }, origin: base } : await start(contenders[name].bin, transport);
    const ctx = await browser.newContext({ ignoreHTTPSErrors: true });
    try {
      await waitReady(ctx, origin);
      const page = await ctx.newPage();
      let encoding;
      page.on("response", (r) => {
        if (encoding === undefined && r.request().method() === "POST" && new URL(r.url()).pathname === path) {
          encoding = r.headers()["content-encoding"] ?? "";
        }
      });
      // Resource timing entries of the RPC request only; the buffer is also capped, so keep the first few.
      await page.addInitScript((apiPath) => {
        window.__rpcProto = [];
        new PerformanceObserver((list) => {
          for (const e of list.getEntries()) {
            if (new URL(e.name).pathname === apiPath && window.__rpcProto.length < 8) window.__rpcProto.push(e.nextHopProtocol);
          }
        }).observe({ type: "resource", buffered: true });
      }, path);
      await page.goto(`${origin}/bench/bench.html?client=${name}`);
      await page.waitForFunction(() => window.bench);
      await page.evaluate(() => window.bench.ready);

      const problems = [];
      if (!(await page.evaluate(() => crossOriginIsolated))) problems.push("page is not crossOriginIsolated");

      const v = await page.evaluate(() => window.bench.validate());
      try {
        deepStrictEqual(v.got, v.want);
      } catch (e) {
        problems.push(`decoded response differs from fixture: ${String(e.message).split("\n")[0]}`);
      }

      const warm = await page.evaluate((c) => window.bench.warmup({ calls: 100, concurrency: c }), CONCURRENCY);
      const max = await page.evaluate((c) => window.bench.runMax({ durationMs: 2000, concurrency: c }), CONCURRENCY);
      const rate = await page.evaluate((r) => window.bench.runRate({ durationMs: 2000, ratePerSec: r }), TARGET_RATE);
      const err = await page.evaluate(() => window.bench.lastError ?? "");
      const protos = await page.evaluate(() => window.__rpcProto);
      const wantProto = transport === "h2tls" ? "h2" : "http/1.1";

      Object.assign(row, {
        callsPerSec: Math.round((max.calls / max.elapsedMs) * 1000),
        p50: pct(rate.latenciesMs, 50),
        lagP99: rate.dispatchLagMs.p99,
        achieved: rate.achievedRate,
        proto: protos[0],
        enc: encoding,
      });
      if (warm.errors || max.failed || rate.failed) {
        problems.push(`errors warmup=${warm.errors} max=${max.errors}+${max.timedOut} rate=${rate.errors}+${rate.timedOut} ${err}`);
      }
      if (!max.calls) problems.push("no calls");
      if (rate.completed !== rate.scheduled) problems.push(`rate completed ${rate.completed} of ${rate.scheduled}`);
      if (rate.achievedRate < 0.95 * TARGET_RATE) problems.push(`achieved rate ${rate.achievedRate.toFixed(1)}/s < 95% of ${TARGET_RATE}`);
      if (!protos.length) problems.push("no resource timing entry for the RPC request");
      else if (protos.some((p) => p !== wantProto)) problems.push(`protocol ${[...new Set(protos)]}, want ${wantProto}`);
      // Envoy's gzip is its own setting, not this repo's -gzip flag.
      if (!isExternal && encoding !== "gzip") problems.push(`content-encoding ${encoding}, want gzip`);
      row.ok = problems.length === 0;
      row.problems = problems.join("; ");
    } catch (e) {
      row.ok = false;
      row.problems = String(e).split("\n")[0];
    } finally {
      await ctx.close();
      proc.kill();
    }
    if (!row.ok) failed++;
    console.log(
      `${row.ok ? "ok  " : "FAIL"} ${name.padEnd(16)} ${transport.padEnd(6)} ${String(row.callsPerSec ?? "-").padStart(6)} calls/s  p50 ${row.p50?.toFixed(2) ?? "-"} ms  lag p99 ${row.lagP99?.toFixed(2) ?? "-"} ms  rate ${row.achieved?.toFixed(0) ?? "-"}/s  ${row.proto ?? ""} ${row.enc ?? ""} ${row.problems ?? ""}`,
    );
  }
}

for (const name of skipNames) console.log(`SKIP ${name.padEnd(16)} ${skipped[name]}`);

// Codec micro benchmark: one page, no server API needed beyond static files.
if (!only.length) {
  const { proc, origin } = await start("rest", "http1");
  const ctx = await browser.newContext();
  try {
    await waitReady(ctx, origin);
    const page = await ctx.newPage();
    await page.goto(`${origin}/bench/bench.html?codec=1`);
    await page.waitForFunction(() => window.bench);
    await page.evaluate(() => window.bench.ready);
    const res = await page.evaluate(() => window.bench.runCodec());
    if (!res.crossOriginIsolated) {
      console.log("FAIL codec page is not crossOriginIsolated");
      failed++;
    }
    console.log(`codec: ${res.rounds} rounds, ${res.warmupMs} ms warmup, batches >= ${res.minBatchMs} ms, ${res.shortBatches} short, isolated ${res.crossOriginIsolated}`);
    const f = (s) => `${s.medianUs.toFixed(1)} (${s.minUs.toFixed(1)}-${s.maxUs.toFixed(1)})`;
    for (const [k, v] of Object.entries(res.ops)) {
      console.log(`codec ${k.padEnd(62)} enc ${f(v.encode).padEnd(18)} dec ${f(v.decode)} us`);
      if (!(v.encode.medianUs > 0 && v.decode.medianUs > 0)) failed++;
    }
  } catch (e) {
    console.log("FAIL codec", String(e).split("\n")[0]);
    failed++;
  } finally {
    await ctx.close();
    proc.kill();
  }
}

if (!external.length) console.log("grpc-web via Envoy not exercised: pass --base <envoy origin> once Envoy runs");
await browser.close();
if (!existsSync(resolve(root, "web/dist/sizes.json"))) failed++;
process.exit(failed ? 1 : 0);
