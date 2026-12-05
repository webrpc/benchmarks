import * as grpcWeb from 'grpc-web';

import * as timeline_pb from './timeline_pb'; // proto import: "timeline.proto"


export class TimelineClient {
  constructor (hostname: string,
               credentials?: null | { [index: string]: string; },
               options?: null | { [index: string]: any; });

  getTimeline(
    request: timeline_pb.TimelineRequest,
    metadata: grpcWeb.Metadata | undefined,
    callback: (err: grpcWeb.RpcError,
               response: timeline_pb.TimelineResponse) => void
  ): grpcWeb.ClientReadableStream<timeline_pb.TimelineResponse>;

  streamTimeline(
    request: timeline_pb.TimelineRequest,
    metadata?: grpcWeb.Metadata
  ): grpcWeb.ClientReadableStream<timeline_pb.StreamTimelineResponse>;

}

export class TimelinePromiseClient {
  constructor (hostname: string,
               credentials?: null | { [index: string]: string; },
               options?: null | { [index: string]: any; });

  getTimeline(
    request: timeline_pb.TimelineRequest,
    metadata?: grpcWeb.Metadata
  ): Promise<timeline_pb.TimelineResponse>;

  streamTimeline(
    request: timeline_pb.TimelineRequest,
    metadata?: grpcWeb.Metadata
  ): grpcWeb.ClientReadableStream<timeline_pb.StreamTimelineResponse>;

}

