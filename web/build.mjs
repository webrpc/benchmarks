// Builds one minified bundle per contender, the codec bundle, bench.html and sizes.json into dist/.
import { build } from "esbuild";
import { cpSync, mkdirSync, rmSync, writeFileSync } from "node:fs";
import { gzipSync } from "node:zlib";

// Contender -> client module under src/clients. The three webrpc servers share one client.
export const contenders = {
  "webrpc-jsonv1": "webrpc",
  "webrpc-jsonv2": "webrpc",
  "webrpc-sonic": "webrpc",
  rest: "rest",
  "grpc-gateway": "grpc-gateway",
  "connect-json": "connect-json",
  "connect-proto": "connect-proto",
  "connect-grpcweb": "connect-grpcweb",
  "grpc-web": "grpc-web",
  "twirp-json": "twirp-json",
  "twirp-proto": "twirp-proto",
};

const common = {
  bundle: true,
  minify: true,
  format: "iife",
  platform: "browser",
  target: "chrome120",
  write: false,
  logLevel: "warning",
  legalComments: "none",
  define: { global: "globalThis" },
};

async function bundle(stdinContents) {
  const res = await build({
    ...common,
    stdin: { contents: stdinContents, resolveDir: new URL("./src", import.meta.url).pathname, loader: "ts" },
  });
  return res.outputFiles[0].contents;
}

const sizeOf = (b) => ({ minBytes: b.length, gzipBytes: gzipSync(b, { level: 9 }).length });
const entry = (client) => `import create from "./clients/${client}"; import { install } from "./harness"; install(create);`;

rmSync("dist", { recursive: true, force: true });
mkdirSync("dist");
cpSync("fixture", "dist/fixture", { recursive: true });

// The harness alone, so each client's own cost can be read as total minus this baseline.
const harness = sizeOf(
  await bundle(`import { install } from "./harness"; install(() => ({ call: async () => {} }));`),
);
const sizes = { harness, contenders: {}, codec: null };

const cache = new Map();
for (const [name, client] of Object.entries(contenders)) {
  if (!cache.has(client)) cache.set(client, await bundle(entry(client)));
  const out = cache.get(client);
  writeFileSync(`dist/${name}.js`, out);
  const s = sizeOf(out);
  sizes.contenders[name] = {
    ...s,
    clientMinBytes: s.minBytes - harness.minBytes,
    clientGzipBytes: s.gzipBytes - harness.gzipBytes,
  };
}

const codec = await bundle(`import "./codec";`);
writeFileSync("dist/codec.js", codec);
sizes.codec = sizeOf(codec);
writeFileSync("dist/sizes.json", JSON.stringify(sizes, null, 2) + "\n");

// ?client=<contender> loads that bundle; ?codec=1 loads the codec bundle.
writeFileSync(
  "dist/bench.html",
  `<!doctype html>
<meta charset="utf-8">
<title>bench</title>
<script>
  const p = new URLSearchParams(location.search);
  const name = p.get("codec") ? "codec" : p.get("client");
  const s = document.createElement("script");
  s.src = name + ".js";
  document.head.append(s);
</script>
`,
);
console.log(`built ${Object.keys(contenders).length} contender bundles + codec into dist/`);
