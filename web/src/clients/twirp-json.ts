import { fromJson, toJson, type JsonValue } from "@bufbuild/protobuf";
import { TimelineRequestSchema, TimelineResponseSchema } from "../../gen/es/timeline_pb";
import { check, text } from "../fixture";
import type { CreateClient } from "../types";
import { fromEs } from "../view";

const path = "/twirp/timeline.v1.Timeline/GetTimeline";

const create: CreateClient = async (baseUrl) => {
  const req = fromJson(TimelineRequestSchema, JSON.parse(await text("request.protojson.json")) as JsonValue);
  const request = async (signal?: AbortSignal) => {
    const res = await fetch(baseUrl + path, {
      method: "POST",
      headers: { "Content-Type": "application/json" },
      body: JSON.stringify(toJson(TimelineRequestSchema, req)),
      signal,
    });
    if (!res.ok) throw new Error(`HTTP ${res.status}`);
    return fromJson(TimelineResponseSchema, JSON.parse(await res.text()) as JsonValue);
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
