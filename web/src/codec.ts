import { fromBinary, fromJsonString, toBinary, toJsonString } from "@bufbuild/protobuf";
import { TimelineResponseSchema } from "../gen/es/timeline_pb";
import { TimelineResponse as GpbResponse } from "../gen/grpcweb/timeline_pb";
import { bytes, text } from "./fixture";
import type { Bench, CodecOp, CodecResult } from "./types";

// Time fn over n iterations, in microseconds per op; the sink keeps the work observable.
let sink: unknown;
function time(n: number, fn: () => unknown): number {
  for (let i = 0; i < Math.min(n, 200); i++) sink = fn();
  const t0 = performance.now();
  for (let i = 0; i < n; i++) sink = fn();
  return ((performance.now() - t0) * 1000) / n;
}

function op(n: number, enc: () => unknown, dec: () => unknown): CodecOp {
  return { encodeUsPerOp: time(n, enc), decodeUsPerOp: time(n, dec) };
}

// All formats work on the 20-tweet response fixture, no network.
const ready = (async () => {
  const [jsonText, pjText, bin] = await Promise.all([
    text("response.json"),
    text("response.protojson.json"),
    bytes("response.bin"),
  ]);
  return { jsonText, pjText, bin };
})();

const bench: Bench = {
  ready: ready.then(() => {}),
  async runCodec({ iterations }): Promise<CodecResult> {
    const { jsonText, pjText, bin } = await ready;
    const obj = JSON.parse(jsonText);
    const msg = fromBinary(TimelineResponseSchema, bin);
    const gpb = GpbResponse.deserializeBinary(bin);
    const out: CodecResult = {
      "json (JSON.stringify/parse)": op(iterations, () => JSON.stringify(obj), () => JSON.parse(jsonText)),
      "protobuf-es binary (toBinary/fromBinary)": op(
        iterations,
        () => toBinary(TimelineResponseSchema, msg),
        () => fromBinary(TimelineResponseSchema, bin),
      ),
      "protobuf-es json (toJsonString/fromJsonString)": op(
        iterations,
        () => toJsonString(TimelineResponseSchema, msg),
        () => fromJsonString(TimelineResponseSchema, pjText),
      ),
      "google-protobuf binary (serializeBinary/deserializeBinary)": op(
        iterations,
        () => gpb.serializeBinary(),
        () => GpbResponse.deserializeBinary(bin),
      ),
    };
    void sink;
    return out;
  },
};
window.bench = bench;
