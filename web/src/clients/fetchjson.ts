import { check, text } from "../fixture";
import type { CreateClient } from "../types";

// Hand-written fetch + JSON.parse, the path a team without codegen ships.
export function fetchJson(path: string, requestFile: string): CreateClient {
  return async (baseUrl) => {
    const body = await text(requestFile);
    return {
      async call() {
        const res = await fetch(baseUrl + path, {
          method: "POST",
          headers: { "Content-Type": "application/json" },
          body,
        });
        if (!res.ok) throw new Error(`HTTP ${res.status}`);
        const out = JSON.parse(await res.text()) as { tweets: { author: { username: string } }[] };
        check(out.tweets.length, out.tweets[0]?.author.username);
      },
    };
  };
}
