import { fromBinary, toBinary } from "@bufbuild/protobuf";
import { TimelineRequestSchema, TimelineResponseSchema } from "../../gen/es/timeline_pb";
import { bytes, check } from "../fixture";
import type { CreateClient } from "../types";
import { fromEs } from "../view";

const path = "/twirp/timeline.v1.Timeline/GetTimeline";

const create: CreateClient = async (baseUrl) => {
  const req = fromBinary(TimelineRequestSchema, await bytes("request.bin"));
  const request = async (signal?: AbortSignal) => {
    const res = await fetch(baseUrl + path, {
      method: "POST",
      headers: { "Content-Type": "application/protobuf" },
      body: toBinary(TimelineRequestSchema, req) as BodyInit,
      signal,
    });
    if (!res.ok) throw new Error(`HTTP ${res.status}`);
    return fromBinary(TimelineResponseSchema, new Uint8Array(await res.arrayBuffer()));
  };
  return {
    async call(signal) {
      const out = await request(signal);
      check(out.tweets.length, out.tweets[0]?.author?.username);
    },
    async view() {
      return fromEs(await request());
    },
  };
};
export default create;
