import { fromJson, type JsonValue } from "@bufbuild/protobuf";
import { TimelineRequestSchema } from "../../gen/es/timeline_pb";
import { text } from "../fixture";
import { createConnectTransport } from "@connectrpc/connect-web";
import { connectClient, fetchFn } from "./connect";
export default connectClient(
  (baseUrl) => createConnectTransport({ baseUrl, useBinaryFormat: false, fetch: fetchFn }),
  async () => fromJson(TimelineRequestSchema, JSON.parse(await text("request.protojson.json")) as JsonValue),
);
