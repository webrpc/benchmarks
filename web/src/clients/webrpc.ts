import { Timeline } from "../../gen/webrpc/timeline.gen";
import { check, text } from "../fixture";
import type { CreateClient } from "../types";
import { fromJson } from "../view";

// One generated client serves webrpc-jsonv1, -jsonv2 and -sonic; only the server differs.
const create: CreateClient = async (baseUrl) => {
  const req = JSON.parse(await text("request.json"));
  const client = new Timeline(baseUrl, (i, init) => fetch(i, init));
  return {
    async call(signal) {
      const res = await client.getTimeline({ req }, undefined, signal);
      check(res.tweets.length, res.tweets[0]?.author.username);
    },
    async view() {
      return fromJson(await client.getTimeline({ req }));
    },
  };
};
export default create;
