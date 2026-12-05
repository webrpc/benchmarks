import { fromBinary, fromJson, toBinary, toJson, type JsonValue } from "@bufbuild/protobuf";
import { TimelineRequestSchema, TimelineResponseSchema } from "../../gen/es/timeline_pb";
import { bytes, check } from "../fixture";
import type { CreateClient } from "../types";

const path = "/twirp/timeline.v1.Timeline/GetTimeline";

export function twirpClient(proto: boolean): CreateClient {
  return async (baseUrl) => {
    const req = fromBinary(TimelineRequestSchema, await bytes("request.bin"));
    return {
      async call() {
        const res = await fetch(baseUrl + path, {
          method: "POST",
          headers: { "Content-Type": proto ? "application/protobuf" : "application/json" },
          body: proto ? toBinary(TimelineRequestSchema, req) : JSON.stringify(toJson(TimelineRequestSchema, req)),
        });
        if (!res.ok) throw new Error(`HTTP ${res.status}`);
        const out = proto
          ? fromBinary(TimelineResponseSchema, new Uint8Array(await res.arrayBuffer()))
          : fromJson(TimelineResponseSchema, JSON.parse(await res.text()) as JsonValue);
        check(out.tweets.length, out.tweets[0]?.author?.username);
      },
    };
  };
}
