import { fromBinary, fromJson, toBinary, toJson, type JsonValue } from "@bufbuild/protobuf";
import { TimelineRequestSchema, TimelineResponseSchema } from "../../gen/es/timeline_pb";
import { bytes, check } from "../fixture";
import type { CreateClient } from "../types";
import { fromEs } from "../view";

const path = "/twirp/timeline.v1.Timeline/GetTimeline";

export function twirpClient(proto: boolean): CreateClient {
  return async (baseUrl) => {
    const req = fromBinary(TimelineRequestSchema, await bytes("request.bin"));
    const request = async (signal?: AbortSignal) => {
      const res = await fetch(baseUrl + path, {
        method: "POST",
        headers: { "Content-Type": proto ? "application/protobuf" : "application/json" },
        body: proto ? toBinary(TimelineRequestSchema, req) : JSON.stringify(toJson(TimelineRequestSchema, req)),
        signal,
      });
      if (!res.ok) throw new Error(`HTTP ${res.status}`);
      return proto
        ? fromBinary(TimelineResponseSchema, new Uint8Array(await res.arrayBuffer()))
        : fromJson(TimelineResponseSchema, JSON.parse(await res.text()) as JsonValue);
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
}
