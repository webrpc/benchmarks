import { fromBinary } from "@bufbuild/protobuf";
import { TimelineRequestSchema } from "../../gen/es/timeline_pb";
import { bytes } from "../fixture";
import { createConnectTransport } from "@connectrpc/connect-web";
import { connectClient, fetchFn } from "./connect";
export default connectClient(
  (baseUrl) => createConnectTransport({ baseUrl, useBinaryFormat: true, fetch: fetchFn }),
  async () => fromBinary(TimelineRequestSchema, await bytes("request.bin")),
);
