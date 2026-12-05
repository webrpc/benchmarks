import { TimelineClient } from "../../gen/grpcweb/timeline_grpc_web_pb";
import { TimelineRequest, type TimelineResponse } from "../../gen/grpcweb/timeline_pb";
import { bytes, check } from "../fixture";
import type { CreateClient } from "../types";
import { fromGpb } from "../view";

// Official grpc-web client in grpcweb mode (binary application/grpc-web+proto), as Envoy's grpc_web filter expects.
// The callback client is used because only it returns a handle that can cancel the request.
const create: CreateClient = async (baseUrl) => {
  const req = TimelineRequest.deserializeBinary(await bytes("request.bin"));
  const client = new TimelineClient(baseUrl, null, null);
  const request = (signal?: AbortSignal) =>
    new Promise<TimelineResponse>((resolve, reject) => {
      const stream = client.getTimeline(req, undefined, (err, res) => (err ? reject(err) : resolve(res)));
      signal?.addEventListener("abort", () => {
        stream.cancel();
        reject(signal.reason);
      });
    });
  return {
    async call(signal) {
      const res = await request(signal);
      const tweets = res.getTweetsList();
      check(tweets.length, tweets[0]?.getAuthor()?.getUsername());
    },
    async view() {
      return fromGpb(await request());
    },
  };
};
export default create;
