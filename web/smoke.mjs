// Smoke check: every contender page against its server, on both transports, in headless Chromium.
// Usage: node web/smoke.mjs [contender ...]   (run `pnpm -C web build` and `go build -o bin/ ./servers/...` first)
import { spawn, execFileSync } from "node:child_process";
import { existsSync } from "node:fs";
import { dirname, resolve } from "node:path";
import { fileURLToPath } from "node:url";
import { chromium } from "playwright";

const root = resolve(dirname(fileURLToPath(import.meta.url)), "..");

// Contender -> server binary. grpc-web is served by the Connect server here (it speaks gRPC-Web);
// the real contender goes through Envoy, which needs CORS, so it is skipped without envoy.
const servers = {
  "webrpc-jsonv1": "webrpc-jsonv1",
  "webrpc-jsonv2": "webrpc-jsonv2",
  "webrpc-sonic": "webrpc-sonic",
  rest: "rest",
  "grpc-gateway": "grpc-gateway",
  "connect-json": "connect",
  "connect-proto": "connect",
  "connect-grpcweb": "connect",
  "twirp-json": "twirp",
  "twirp-proto": "twirp",
  "grpc-web": "connect",
};
const transports = ["http1", "h2tls"];
const only = process.argv.slice(2);
const names = Object.keys(servers).filter((n) => !only.length || only.includes(n));

const hasEnvoy = (() => {
  try {
    execFileSync("which", ["envoy"], { stdio: "ignore" });
    return true;
  } catch {
    return false;
  }
})();

let nextPort = 18700;

async function start(bin, transport) {
  const port = nextPort++;
  const proc = spawn(
    resolve(root, "bin", bin),
    ["-addr", `127.0.0.1:${port}`, "-transport", transport, "-static", resolve(root, "web/dist"), "-gzip",
     "-cert", resolve(root, "certs/cert.pem"), "-key", resolve(root, "certs/key.pem")],
    { cwd: root, stdio: "ignore" },
  );
  const origin = `${transport === "h2tls" ? "https" : "http"}://127.0.0.1:${port}`;
  for (let i = 0; i < 100; i++) {
    try {
      const r = await fetch(`${origin}/bench/bench.html`);
      if (r.ok) break;
    } catch {
      if (transport === "h2tls") break; // node fetch rejects the self-signed cert; the port is up
    }
    await new Promise((r) => setTimeout(r, 100));
  }
  if (transport === "h2tls") await new Promise((r) => setTimeout(r, 500));
  return { proc, origin };
}

const pct = (a, p) => {
  const s = [...a].sort((x, y) => x - y);
  return s[Math.min(s.length - 1, Math.floor((p / 100) * s.length))];
};

const browser = await chromium.launch();
const rows = [];
let failed = 0;

for (const transport of transports) {
  for (const name of names) {
    const row = { name, transport };
    rows.push(row);
    const { proc, origin } = await start(servers[name], transport);
    try {
      const ctx = await browser.newContext({ ignoreHTTPSErrors: true });
      const page = await ctx.newPage();
      const apiHeaders = [];
      page.on("response", (r) => {
        if (r.request().method() === "POST" && apiHeaders.length < 1) apiHeaders.push(r.headers());
      });
      await page.goto(`${origin}/bench/bench.html?client=${name}`);
      await page.waitForFunction(() => window.bench);
      await page.evaluate(() => window.bench.ready);
      await page.evaluate(() => window.bench.warmup({ calls: 100, concurrency: 4 }));
      const max = await page.evaluate(() => window.bench.runMax({ durationMs: 2000, concurrency: 8 }));
      const rate = await page.evaluate(() => window.bench.runRate({ durationMs: 2000, ratePerSec: 200 }));
      const err = await page.evaluate(() => window.bench.lastError ?? "");
      const proto = await page.evaluate(
        () => performance.getEntriesByType("resource").filter((e) => e.initiatorType === "fetch").at(-1)?.nextHopProtocol,
      );
      const enc = apiHeaders[0]?.["content-encoding"];
      const wantProto = transport === "h2tls" ? "h2" : "http/1.1";

      Object.assign(row, {
        callsPerSec: Math.round((max.calls / max.elapsedMs) * 1000),
        p50: pct(rate.latenciesMs, 50),
        proto,
        enc,
      });
      const problems = [];
      if (max.errors || rate.errors) problems.push(`errors max=${max.errors} rate=${rate.errors} ${err}`);
      if (!max.calls) problems.push("no calls");
      if (!rate.latenciesMs.length) problems.push("empty latency list");
      if (proto !== wantProto) problems.push(`protocol ${proto}, want ${wantProto}`);
      if (enc !== "gzip") problems.push(`content-encoding ${enc}, want gzip`);
      row.ok = problems.length === 0;
      row.problems = problems.join("; ");
      await ctx.close();
    } catch (e) {
      row.ok = false;
      row.problems = String(e).split("\n")[0];
    } finally {
      proc.kill();
    }
    if (!row.ok) failed++;
    console.log(
      `${row.ok ? "ok  " : "FAIL"} ${name.padEnd(16)} ${transport.padEnd(6)} ${String(row.callsPerSec ?? "-").padStart(6)} calls/s  p50 ${row.p50?.toFixed(2) ?? "-"} ms  ${row.proto ?? ""} ${row.enc ?? ""} ${row.problems ?? ""}`,
    );
  }
}

// Codec micro benchmark: one page, no server API needed beyond static files.
{
  const { proc, origin } = await start("rest", "http1");
  try {
    const page = await browser.newPage();
    await page.goto(`${origin}/bench/bench.html?codec=1`);
    await page.waitForFunction(() => window.bench);
    await page.evaluate(() => window.bench.ready);
    const res = await page.evaluate(() => window.bench.runCodec({ iterations: 2000 }));
    for (const [k, v] of Object.entries(res)) {
      console.log(`codec ${k.padEnd(60)} enc ${v.encodeUsPerOp.toFixed(1)} us  dec ${v.decodeUsPerOp.toFixed(1)} us`);
      if (!(v.encodeUsPerOp > 0 && v.decodeUsPerOp > 0)) failed++;
    }
  } catch (e) {
    console.log("FAIL codec", String(e).split("\n")[0]);
    failed++;
  } finally {
    proc.kill();
  }
}

console.log(hasEnvoy ? "envoy found: grpc-web via Envoy is not exercised yet (needs CORS), track B" : "skip grpc-web via Envoy: envoy not on PATH");
await browser.close();
if (!existsSync(resolve(root, "web/dist/sizes.json"))) failed++;
process.exit(failed ? 1 : 0);
