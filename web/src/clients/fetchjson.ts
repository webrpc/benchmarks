import { check, text } from "../fixture";
import type { CreateClient, View } from "../types";
import { fromJson } from "../view";

type Response = Parameters<typeof fromJson>[0];

// Hand-written fetch + JSON.parse, the path a team without codegen ships.
export function fetchJson(path: string, requestFile: string): CreateClient {
  return async (baseUrl) => {
    // Parsed once, stringified in every call, so encode work matches the clients that encode per call.
    const req: unknown = JSON.parse(await text(requestFile));
    const request = async (signal?: AbortSignal): Promise<Response> => {
      const res = await fetch(baseUrl + path, {
        method: "POST",
        headers: { "Content-Type": "application/json" },
        body: JSON.stringify(req),
        signal,
      });
      if (!res.ok) throw new Error(`HTTP ${res.status}`);
      return JSON.parse(await res.text()) as Response;
    };
    return {
      async call(signal) {
        const out = await request(signal);
        check(out.tweets.length, out.tweets[0]?.author.username);
      },
      async view(): Promise<View> {
        return fromJson(await request());
      },
    };
  };
}
