// Browser load runner: drives one bench page (or several tabs of it) in headless Chromium and prints one JSON object.
//
//   node runner.mjs --url <bench page url incl ?client=X> --mode max|rate|codec \
//     [--duration-ms 5000] [--concurrency 6] [--rate 200] [--tabs 1] [--warmup-calls 100] [--out result.json]
//
// stdout: one JSON summary. --out: the full result (raw latencies, every codec round).
// Exit code 1 if validate() fails, a tab is not crossOriginIsolated, or errors exceed 0.1% of calls.
// Chromium's own connection limits apply (6 per host on HTTP/1.1, 1 on h2); nothing here works around them.
import { deepStrictEqual } from "node:assert/strict";
import { writeFileSync } from "node:fs";
import { parseArgs } from "node:util";
import { chromium } from "playwright";

const { values: a } = parseArgs({
  options: {
    url: { type: "string" },
    mode: { type: "string" },
    "duration-ms": { type: "string", default: "5000" },
    concurrency: { type: "string", default: "6" },
    rate: { type: "string", default: "200" },
    tabs: { type: "string", default: "1" },
    "warmup-calls": { type: "string", default: "100" },
    out: { type: "string" },
  },
});
const die = (msg) => {
  console.error(`runner: ${msg}`);
  process.exit(2);
};
if (!a.url) die("--url is required");
if (!["max", "rate", "codec"].includes(a.mode ?? "")) die("--mode must be max, rate or codec");
const durationMs = Number(a["duration-ms"]);
const concurrency = Number(a.concurrency);
const rate = Number(a.rate);
const tabs = a.mode === "codec" ? 1 : Math.max(1, Number(a.tabs));
const warmupCalls = Number(a["warmup-calls"]);
const ERROR_LIMIT = 0.001;

const pct = (s, p) => (s.length ? s[Math.min(s.length - 1, Math.floor((p / 100) * s.length))] : 0);
const split = (total, n) => Array.from({ length: n }, (_, i) => Math.floor(total / n) + (i < total % n ? 1 : 0));

// Flags keep timers and rendering at full speed when several tabs are open and none has focus.
const browser = await chromium.launch({
  args: [
    "--disable-background-timer-throttling",
    "--disable-renderer-backgrounding",
    "--disable-backgrounding-occluded-windows",
  ],
});
const result = {
  url: a.url,
  mode: a.mode,
  chromium: browser.version(),
  userAgent: undefined,
  crossOriginIsolated: undefined,
  tabs,
  ok: true,
  failures: [],
};
const fail = (msg) => {
  result.ok = false;
  result.failures.push(msg);
};

try {
  const ctx = await browser.newContext({ ignoreHTTPSErrors: true });
  const pages = [];
  for (let i = 0; i < tabs; i++) {
    const page = await ctx.newPage();
    await page.goto(a.url);
    await page.waitForFunction(() => window.bench);
    // bench.ready rejects when the page is not crossOriginIsolated, so a bad deployment fails here.
    await page.evaluate(() => window.bench.ready);
    pages.push(page);
  }
  result.userAgent = await pages[0].evaluate(() => navigator.userAgent);
  const isolated = await Promise.all(pages.map((p) => p.evaluate(() => crossOriginIsolated)));
  result.crossOriginIsolated = isolated.every(Boolean);
  if (!result.crossOriginIsolated) fail("a tab is not crossOriginIsolated");

  if (a.mode === "codec") {
    const res = await pages[0].evaluate(() => window.bench.runCodec());
    if (a.out) writeFileSync(a.out, JSON.stringify(res, null, 2) + "\n");
    result.seed = res.seed;
    result.rounds = res.rounds;
    result.shortBatches = res.shortBatches;
    result.ops = Object.fromEntries(
      Object.entries(res.ops).map(([k, v]) => [
        k,
        { encodeMedianUs: v.encode.medianUs, decodeMedianUs: v.decode.medianUs, decodeReturns: v.decodeReturns },
      ]),
    );
    if (!res.crossOriginIsolated) fail("codec run was not crossOriginIsolated");
  } else {
    // The first RPC response seen during validate(): its protocol and Content-Encoding prove the wire is as intended.
    const cdp = await ctx.newCDPSession(pages[0]);
    await cdp.send("Network.enable");
    const wire = [];
    cdp.on("Network.responseReceived", (e) => {
      if ((e.type !== "Fetch" && e.type !== "XHR") || new URL(e.response.url).pathname.startsWith("/bench/")) return;
      const h = Object.fromEntries(Object.entries(e.response.headers).map(([k, v]) => [k.toLowerCase(), v]));
      wire.push({ url: e.response.url, status: e.response.status, protocol: e.response.protocol, contentEncoding: h["content-encoding"] ?? "" });
    });
    const v = await pages[0].evaluate(() => window.bench.validate());
    result.wire = wire[0];
    try {
      deepStrictEqual(v.got, v.want);
    } catch (e) {
      fail(`validate: decoded response differs from fixture: ${String(e.message).split("\n")[0]}`);
    }

    // Every tab warms at its own share of the concurrency, so all connections exist before timing.
    const shares = split(concurrency, Math.min(tabs, concurrency)).filter((c) => c > 0);
    const active = pages.slice(0, a.mode === "max" ? shares.length : tabs);
    const warm = await Promise.all(
      active.map((p, i) =>
        p.evaluate((o) => window.bench.warmup(o), { calls: warmupCalls, concurrency: a.mode === "max" ? shares[i] : Math.max(1, Math.ceil(concurrency / tabs)) }),
      ),
    );
    const warmErrors = warm.reduce((n, w) => n + w.errors, 0);
    result.activeTabs = active.length;

    if (a.mode === "max") {
      result.concurrency = concurrency;
      result.durationMs = durationMs;
      console.error("matrix:measure-start");
      const runs = await Promise.all(
        active.map((p, i) => p.evaluate((o) => window.bench.runMax(o), { durationMs, concurrency: shares[i] })),
      );
      console.error("matrix:measure-end");
      const calls = runs.reduce((n, r) => n + r.calls, 0);
      const errors = runs.reduce((n, r) => n + r.errors + r.timedOut, 0);
      Object.assign(result, {
        calls,
        errors,
        late: runs.reduce((n, r) => n + r.late, 0),
        callsPerSec: calls / (durationMs / 1000),
        warmupErrors: warmErrors,
        perTab: runs.map((r, i) => ({ concurrency: shares[i], calls: r.calls, errors: r.errors, timedOut: r.timedOut })),
      });
      if (!calls) fail("no calls completed");
      if (errors > ERROR_LIMIT * (calls + errors)) fail(`errors ${errors} of ${calls + errors} calls exceed 0.1%`);
      result.lastError = (await Promise.all(active.map((p) => p.evaluate(() => window.bench.lastError ?? "")))).find(Boolean);
    } else {
      const perTabRate = rate / tabs;
      result.targetRate = rate;
      result.durationMs = durationMs;
      console.error("matrix:measure-start");
      const runs = await Promise.all(
        active.map((p) => p.evaluate((o) => window.bench.runRate(o), { durationMs, ratePerSec: perTabRate })),
      );
      console.error("matrix:measure-end");
      const lat = runs.flatMap((r) => r.latenciesMs).sort((x, y) => x - y);
      const scheduled = runs.reduce((n, r) => n + r.scheduled, 0);
      const completed = runs.reduce((n, r) => n + r.completed, 0);
      const errors = runs.reduce((n, r) => n + r.errors, 0);
      const timedOut = runs.reduce((n, r) => n + r.timedOut, 0);
      const elapsedMs = Math.max(...runs.map((r) => r.elapsedMs));
      Object.assign(result, {
        scheduled,
        completed,
        errors,
        timedOut,
        p50Ms: pct(lat, 50),
        p90Ms: pct(lat, 90),
        p99Ms: pct(lat, 99),
        maxMs: lat.at(-1) ?? 0,
        achievedRate: elapsedMs ? completed / (elapsedMs / 1000) : 0,
        // Per-tab p99s cannot be merged; the worst tab is reported.
        dispatchLagP99Ms: Math.max(...runs.map((r) => r.dispatchLagMs.p99)),
        deliveryLagP99Ms: Math.max(...runs.map((r) => r.deliveryLagMs.p99)),
        warmupErrors: warmErrors,
      });
      if (!completed) fail("no calls completed");
      if (errors + timedOut > ERROR_LIMIT * scheduled) fail(`errors ${errors}+${timedOut} timed out of ${scheduled} calls exceed 0.1%`);
      result.lastError = (await Promise.all(active.map((p) => p.evaluate(() => window.bench.lastError ?? "")))).find(Boolean);
      if (a.out) result.latenciesMs = lat;
    }
    if (warmErrors) fail(`${warmErrors} warmup errors`);
    if (a.out) writeFileSync(a.out, JSON.stringify(result, null, 2) + "\n");
    delete result.latenciesMs;
  }
} catch (e) {
  fail(String(e).split("\n")[0]);
} finally {
  await browser.close();
}
console.log(JSON.stringify(result));
process.exit(result.ok ? 0 : 1);
