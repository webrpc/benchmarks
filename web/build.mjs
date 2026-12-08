// Builds one minified bundle per contender (harness + client), the codec bundle, bench.html and sizes.json into dist/.
//
// sizes.json (bytes; gzip is level 9 and always measured on its own bundle, never derived by subtraction):
//   page                 bench.html
//   harness              harness + scheduler worker alone, for reference
//   contenders.<name>:
//     client             standalone client-only bundle: the client module and the generated code it needs,
//                        without harness, fixture loading or validation helpers
//     script             dist/<name>.js as served: harness + client
//     shippedGzipBytes   page.gzipBytes + script.gzipBytes, what the browser downloads
//   codec                dist/codec.js, the micro benchmark bundle (not a shipped size)
import { build } from "esbuild";
import { cpSync, mkdirSync, rmSync, writeFileSync } from "node:fs";
import { gzipSync } from "node:zlib";
import { fileURLToPath } from "node:url";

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

const srcDir = fileURLToPath(new URL("./src", import.meta.url));

async function bundle(stdinContents, plugins = []) {
  const res = await build({
    ...common,
    plugins,
    stdin: { contents: stdinContents, resolveDir: srcDir, loader: "ts" },
  });
  return res.outputFiles[0].contents;
}

// For client-only sizes: bench plumbing the clients import (fixture loading, validation views) is stubbed out.
const stubBenchPlumbing = {
  name: "stub-bench-plumbing",
  setup(b) {
    b.onResolve({ filter: /\/(fixture|view)$/ }, (a) => ({ path: a.path.split("/").pop(), namespace: "stub" }));
    b.onLoad({ filter: /.*/, namespace: "stub" }, () => ({
      contents:
        "export const text=()=>'',bytes=()=>new Uint8Array(),check=()=>{},baseUrl=()=>'',fromJson=()=>0,fromEs=()=>0,fromGpb=()=>0,fromPbTs=()=>0;",
      loader: "js",
    }));
  },
};

const sizeOf = (b) => ({ minBytes: b.length, gzipBytes: gzipSync(b, { level: 9 }).length });
// Assigning to a global keeps the client reachable, so the bundler cannot drop it.
const clientOnlyEntry = (client) => `import create from "./clients/${client}"; globalThis.__create = create;`;
const entry = (client) => `import create from "./clients/${client}"; import { install } from "./harness"; install(create);`;

rmSync("dist", { recursive: true, force: true });
mkdirSync("dist");
cpSync("fixture", "dist/fixture", { recursive: true });

// ?client=<contender> loads that bundle; ?codec=1 loads the codec bundle.
const html = `<!doctype html>
<meta charset="utf-8">
<title>bench</title>
<script>
  const p = new URLSearchParams(location.search);
  const name = p.get("codec") ? "codec" : p.get("client");
  const s = document.createElement("script");
  s.src = name + ".js";
  document.head.append(s);
</script>
`;
writeFileSync("dist/bench.html", html);

const page = sizeOf(Buffer.from(html));
const harness = sizeOf(
  await bundle(`import { install } from "./harness"; install(() => ({ call: async () => {}, view: async () => 0 }));`),
);
const sizes = { page, harness, contenders: {}, codec: null };

const cache = new Map();
for (const [name, client] of Object.entries(contenders)) {
  if (!cache.has(client)) {
    cache.set(client, {
      script: await bundle(entry(client)),
      clientOnly: await bundle(clientOnlyEntry(client), [stubBenchPlumbing]),
    });
  }
  const { script, clientOnly } = cache.get(client);
  writeFileSync(`dist/${name}.js`, script);
  const scriptSize = sizeOf(script);
  sizes.contenders[name] = {
    client: sizeOf(clientOnly),
    script: scriptSize,
    shippedGzipBytes: page.gzipBytes + scriptSize.gzipBytes,
  };
}

const codec = await bundle(`import "./codec";`);
writeFileSync("dist/codec.js", codec);
sizes.codec = sizeOf(codec);
writeFileSync("dist/sizes.json", JSON.stringify(sizes, null, 2) + "\n");

console.log(`built ${Object.keys(contenders).length} contender bundles + codec into dist/`);
