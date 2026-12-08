import { fromBinary, fromJsonString, toBinary, toJsonString } from "@bufbuild/protobuf";
import { TimelineResponseSchema as Schema } from "../gen/es/timeline_pb";
import { TimelineResponse as GpbResponse } from "../gen/grpcweb/timeline_pb";
import { TimelineResponse as PbTsResponse } from "../gen/protobuf-ts/timeline";
import { bytes, requireIsolation, text } from "./fixture";
import type { Bench, CodecOp, CodecOptions, CodecResult, Stat, View } from "./types";
import { fromEs, fromGpb, fromJson, fromPbTs, touch } from "./view";

// All formats work on the 20-tweet response fixture, no network.
const ready = (async () => {
  const [jsonText, pjText, bin] = await Promise.all([
    text("response.json"),
    text("response.protojson.json"),
    bytes("response.bin"),
  ]);
  return { jsonText, pjText, bin };
})();

interface Op {
  name: string;
  encode: () => string | Uint8Array;
  decode: () => unknown;
  // Decodes an encode() output with the same format, normalized to a View.
  encodedView: (out: string | Uint8Array) => View;
  decodedView: (out: unknown) => View;
  decodeTouch: (out: unknown) => number;
  decodeReturns: CodecOp["decodeReturns"];
}

// One timed function: either the encode or the decode direction of an op.
interface Fn {
  op: Op;
  dir: "encode" | "decode";
  run: () => unknown;
  touch: (out: unknown) => number;
  expected: number;
}

const bytesOrLen = (o: unknown) => (o as { length: number }).length;
const esTouch = (o: unknown) => touch(o as View);

// mulberry32: a small seeded PRNG so a run's round order can be replayed from its recorded seed.
function prng(seed: number): () => number {
  let a = seed >>> 0;
  return () => {
    a = (a + 0x6d2b79f5) >>> 0;
    let t = a;
    t = Math.imul(t ^ (t >>> 15), t | 1);
    t ^= t + Math.imul(t ^ (t >>> 7), t | 61);
    return ((t ^ (t >>> 14)) >>> 0) / 4294967296;
  };
}

function shuffle<T>(a: T[], rand: () => number): T[] {
  for (let i = a.length - 1; i > 0; i--) {
    const j = Math.floor(rand() * (i + 1));
    [a[i], a[j]] = [a[j], a[i]];
  }
  return a;
}

const median = (v: number[]) => {
  const s = [...v].sort((a, b) => a - b);
  return s.length % 2 ? s[(s.length - 1) / 2] : (s[s.length / 2 - 1] + s[s.length / 2]) / 2;
};

// A sink the optimizer cannot prove unused; every iteration adds a value derived from its output.
let sink = 0;

function batch(f: Fn, n: number): { ms: number; acc: number } {
  let acc = 0;
  const t0 = performance.now();
  for (let i = 0; i < n; i++) acc += f.touch(f.run());
  const ms = performance.now() - t0;
  sink += acc;
  return { ms, acc };
}

const bench: Bench = {
  ready: Promise.resolve().then(requireIsolation).then(() => ready).then(() => {}),
  async runCodec({ warmupMs = 1000, rounds = 7, minBatchMs = 20, seed = (Math.random() * 2 ** 32) >>> 0 }: CodecOptions = {}): Promise<CodecResult> {
    requireIsolation();
    const rand = prng(seed);
    const { jsonText, pjText, bin } = await ready;
    const want = fromJson(JSON.parse(jsonText));
    const wantJson = JSON.stringify(want);
    const obj = JSON.parse(jsonText);
    const msg = fromBinary(Schema, bin);
    const gpb = GpbResponse.deserializeBinary(bin);
    const pts = PbTsResponse.fromBinary(bin);

    const ops: Op[] = [
      {
        name: "json (JSON.stringify/parse)",
        encode: () => JSON.stringify(obj),
        decode: () => JSON.parse(jsonText),
        encodedView: (o) => fromJson(JSON.parse(o as string)),
        decodedView: (o) => fromJson(o as Parameters<typeof fromJson>[0]),
        decodeTouch: (o) => esTouch(o),
        decodeReturns: "plain-object",
      },
      {
        name: "protobuf-es binary (toBinary/fromBinary)",
        encode: () => toBinary(Schema, msg),
        decode: () => fromBinary(Schema, bin),
        encodedView: (o) => fromEs(fromBinary(Schema, o as Uint8Array)),
        decodedView: (o) => fromEs(o as typeof msg),
        decodeTouch: (o) => (o as typeof msg).tweets.length + (o as typeof msg).nextCursor.length,
        decodeReturns: "typed-message",
      },
      {
        name: "protobuf-es json (toJsonString/fromJsonString)",
        encode: () => toJsonString(Schema, msg),
        decode: () => fromJsonString(Schema, pjText),
        encodedView: (o) => fromEs(fromJsonString(Schema, o as string)),
        decodedView: (o) => fromEs(o as typeof msg),
        decodeTouch: (o) => (o as typeof msg).tweets.length + (o as typeof msg).nextCursor.length,
        decodeReturns: "typed-message",
      },
      {
        // What @protobuf-ts/twirp-transport does per call: toBinary on send, fromBinary on the response bytes.
        name: "protobuf-ts binary (toBinary/fromBinary, twirp-proto)",
        encode: () => PbTsResponse.toBinary(pts),
        decode: () => PbTsResponse.fromBinary(bin),
        encodedView: (o) => fromPbTs(PbTsResponse.fromBinary(o as Uint8Array)),
        decodedView: (o) => fromPbTs(o as typeof pts),
        decodeTouch: (o) => (o as typeof pts).tweets.length + (o as typeof pts).nextCursor.length,
        decodeReturns: "typed-message",
      },
      {
        // What @protobuf-ts/twirp-transport does per call: toJsonString on send, fromJson(response.json()) on receive.
        name: "protobuf-ts json (toJsonString / fromJson(JSON.parse), twirp-json)",
        encode: () => PbTsResponse.toJsonString(pts),
        decode: () => PbTsResponse.fromJson(JSON.parse(pjText)),
        encodedView: (o) => fromPbTs(PbTsResponse.fromJson(JSON.parse(o as string))),
        decodedView: (o) => fromPbTs(o as typeof pts),
        decodeTouch: (o) => (o as typeof pts).tweets.length + (o as typeof pts).nextCursor.length,
        decodeReturns: "typed-message",
      },
      {
        name: "google-protobuf binary (serializeBinary/deserializeBinary)",
        encode: () => gpb.serializeBinary(),
        decode: () => GpbResponse.deserializeBinary(bin),
        encodedView: (o) => fromGpb(GpbResponse.deserializeBinary(o as Uint8Array)),
        decodedView: (o) => fromGpb(o as GpbResponse),
        decodeTouch: (o) => (o as GpbResponse).getTweetsList().length + (o as GpbResponse).getNextCursor().length,
        decodeReturns: "typed-message",
      },
    ];

    // Correctness first, untimed: every output must carry the fixture's data.
    const fns: Fn[] = [];
    for (const op of ops) {
      const enc = op.encode();
      if (JSON.stringify(op.encodedView(enc)) !== wantJson) throw new Error(`${op.name}: encode output differs from the fixture`);
      fns.push({ op, dir: "encode", run: op.encode, touch: bytesOrLen, expected: bytesOrLen(enc) });
      const dec = op.decode();
      if (JSON.stringify(op.decodedView(dec)) !== wantJson) throw new Error(`${op.name}: decode output differs from the fixture`);
      fns.push({ op, dir: "decode", run: op.decode, touch: op.decodeTouch, expected: op.decodeTouch(dec) });
    }

    // Warm every function for warmupMs before any measurement.
    for (const f of fns) {
      for (const t0 = performance.now(); performance.now() - t0 < warmupMs; ) batch(f, 50);
    }

    // Size each batch so it runs at least minBatchMs, with headroom.
    const size = new Map<Fn, number>();
    for (const f of fns) {
      let n = 8;
      for (;;) {
        const { ms } = batch(f, n);
        if (ms >= minBatchMs * 1.5) break;
        n = Math.ceil(n * Math.max(1.5, (minBatchMs * 1.5 * 1.1) / Math.max(ms, 0.001)));
      }
      size.set(f, n);
    }

    const samples = new Map<Fn, number[]>(fns.map((f) => [f, []]));
    let shortBatches = 0;
    for (let r = 0; r < rounds; r++) {
      for (const f of shuffle([...fns], rand)) {
        const n = size.get(f)!;
        const { ms, acc } = batch(f, n);
        if (acc !== n * f.expected) throw new Error(`${f.op.name} ${f.dir}: output checksum drifted`);
        if (ms < minBatchMs) shortBatches++;
        samples.get(f)!.push((ms * 1000) / n);
      }
    }
    void sink;

    const stat = (f: Fn): Stat => {
      const s = samples.get(f)!;
      return { medianUs: median(s), minUs: Math.min(...s), maxUs: Math.max(...s), samplesUs: s, batchSize: size.get(f)! };
    };
    const out: Record<string, CodecOp> = {};
    for (const op of ops) {
      out[op.name] = {
        encode: stat(fns.find((f) => f.op === op && f.dir === "encode")!),
        decode: stat(fns.find((f) => f.op === op && f.dir === "decode")!),
        decodeReturns: op.decodeReturns,
      };
    }
    const brand = navigator.userAgent.match(/(?:Headless)?Chrome\/([\d.]+)/);
    return {
      crossOriginIsolated: self.crossOriginIsolated,
      seed,
      userAgent: navigator.userAgent,
      chromiumVersion: brand?.[1] ?? "unknown",
      typedDecodeNote:
        "webrpc's TypeScript client JSON.parses the body and returns the plain object, so the json ops return plain objects; the protobuf-es, protobuf-ts and google-protobuf ops return typed message instances.",
      rounds,
      warmupMs,
      minBatchMs,
      shortBatches,
      ops: out,
    };
  },
};
window.bench = bench;
