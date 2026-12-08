import createOpenapiClient from "openapi-fetch";
import type { components, paths } from "../../gen/openapi/timeline";
import { check, text } from "../fixture";
import type { CreateClient, View } from "../types";
import { fromJson } from "../view";

type Request = components["schemas"]["v1TimelineRequest"];
type Response = Parameters<typeof fromJson>[0];

// openapi-fetch typed by openapi-typescript output from protoc-gen-openapiv2, the usual typed grpc-gateway web stack.
const create: CreateClient = async (baseUrl) => {
  const req = JSON.parse(await text("request.protojson.json")) as Request;
  const client = createOpenapiClient<paths>({ baseUrl });
  const request = async (signal?: AbortSignal): Promise<Response> => {
    const { data, error, response } = await client.POST("/v1/timeline", { body: req, signal });
    if (error !== undefined || !data) throw new Error(`HTTP ${response.status}`);
    return data as unknown as Response;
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
export default create;
