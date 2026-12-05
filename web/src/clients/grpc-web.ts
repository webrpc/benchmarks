import { TimelinePromiseClient } from "../../gen/grpcweb/timeline_grpc_web_pb";
import { TimelineRequest } from "../../gen/grpcweb/timeline_pb";
import { bytes, check } from "../fixture";
import type { CreateClient } from "../types";

// Official grpc-web client in grpcweb mode (binary application/grpc-web+proto), as Envoy's grpc_web filter expects.
const create: CreateClient = async (baseUrl) => {
  const req = TimelineRequest.deserializeBinary(await bytes("request.bin"));
  const client = new TimelinePromiseClient(baseUrl, null, null);
  return {
    async call() {
      const res = await client.getTimeline(req, {});
      const tweets = res.getTweetsList();
      check(tweets.length, tweets[0]?.getAuthor()?.getUsername());
    },
  };
};
export default create;
