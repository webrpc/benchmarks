import { createClient } from "@connectrpc/connect";
import { createConnectTransport, createGrpcWebTransport } from "@connectrpc/connect-web";
import { fromBinary } from "@bufbuild/protobuf";
import { Timeline, TimelineRequestSchema } from "../../gen/es/timeline_pb";
import { bytes, check } from "../fixture";
import type { CreateClient } from "../types";

type Kind = "connect-json" | "connect-proto" | "connect-grpcweb";

export function connectClient(kind: Kind): CreateClient {
  return async (baseUrl) => {
    const req = fromBinary(TimelineRequestSchema, await bytes("request.bin"));
    const fetchFn: typeof fetch = (i, init) => fetch(i, init);
    const transport =
      kind === "connect-grpcweb"
        ? createGrpcWebTransport({ baseUrl, fetch: fetchFn })
        : createConnectTransport({ baseUrl, useBinaryFormat: kind === "connect-proto", fetch: fetchFn });
    const client = createClient(Timeline, transport);
    return {
      async call() {
        const res = await client.getTimeline(req);
        check(res.tweets.length, res.tweets[0]?.author?.username);
      },
    };
  };
}
