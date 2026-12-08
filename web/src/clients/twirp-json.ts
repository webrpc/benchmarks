import { TwirpFetchTransport } from "@protobuf-ts/twirp-transport";
import { TimelineClient } from "../../gen/protobuf-ts/timeline.client";
import { TimelineRequest } from "../../gen/protobuf-ts/timeline";
import { check, text } from "../fixture";
import type { CreateClient } from "../types";
import { fromPbTs } from "../view";

const create: CreateClient = async (baseUrl) => {
  const client = new TimelineClient(new TwirpFetchTransport({ baseUrl: baseUrl + "/twirp", sendJson: true, useProtoMethodName: true }));
  const req = TimelineRequest.fromJsonString(await text("request.protojson.json"));
  const request = async (signal?: AbortSignal) => (await client.getTimeline(req, { abort: signal })).response;
  return {
    async call(signal) {
      const out = await request(signal);
      check(out.tweets.length, out.tweets[0]?.author?.username);
    },
    async view() {
      return fromPbTs(await request());
    },
  };
};
export default create;
