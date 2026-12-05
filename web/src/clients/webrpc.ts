import { Timeline } from "../../gen/webrpc/timeline.gen";
import { check, text } from "../fixture";
import type { CreateClient } from "../types";

// One generated client serves webrpc-jsonv1, -jsonv2 and -sonic; only the server differs.
const create: CreateClient = async (baseUrl) => {
  const req = JSON.parse(await text("request.json"));
  const client = new Timeline(baseUrl, (i, init) => fetch(i, init));
  return {
    async call() {
      const res = await client.getTimeline({ req });
      check(res.tweets.length, res.tweets[0]?.author.username);
    },
  };
};
export default create;
