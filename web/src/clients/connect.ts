import { createClient, type Transport } from "@connectrpc/connect";
import { Timeline, type TimelineRequest } from "../../gen/es/timeline_pb";
import { check } from "../fixture";
import type { CreateClient } from "../types";
import { fromEs } from "../view";

// The transport is built by each contender's own module, so a bundle only carries the protocol it uses.
// loadRequest decodes the request fixture in the contender's own format, so no other codec is bundled.
export function connectClient(makeTransport: (baseUrl: string) => Transport, loadRequest: () => Promise<TimelineRequest>): CreateClient {
  return async (baseUrl) => {
    const req = await loadRequest();
    const client = createClient(Timeline, makeTransport(baseUrl));
    return {
      async call(signal) {
        const res = await client.getTimeline(req, { signal });
        check(res.tweets.length, res.tweets[0]?.author?.username);
      },
      async view() {
        return fromEs(await client.getTimeline(req));
      },
    };
  };
}

export const fetchFn: typeof fetch = (i, init) => fetch(i, init);
