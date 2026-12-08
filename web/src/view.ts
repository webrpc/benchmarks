import type { TimelineResponse } from "../gen/es/timeline_pb";
import type { TimelineResponse as GpbResponse } from "../gen/grpcweb/timeline_pb";
import type { TimelineResponse as PbTsResponse } from "../gen/protobuf-ts/timeline";
import type { View } from "./types";

interface JsonTweet {
  id: string;
  text: string;
  author: { username: string; followersCount: number | string };
  metrics: { likeCount: number | string };
  replyToId?: string;
  createdAt: string;
}

// Wire JSON (webrpc, REST) and protojson share field names; they differ in int64 as number vs string
// and in omitted defaults, which String() and ?? "" normalize.
export function fromJson(o: { tweets: JsonTweet[]; nextCursor: string }): View {
  return {
    nextCursor: o.nextCursor,
    tweets: o.tweets.map((t) => [
      t.id,
      t.text,
      t.author.username,
      String(t.author.followersCount),
      String(t.metrics.likeCount),
      t.replyToId ?? "",
      Date.parse(t.createdAt),
    ]),
  };
}

export function fromEs(r: TimelineResponse): View {
  return {
    nextCursor: r.nextCursor,
    tweets: r.tweets.map((t) => [
      t.id,
      t.text,
      t.author?.username ?? "",
      String(t.author?.followersCount ?? 0n),
      String(t.metrics?.likeCount ?? 0n),
      t.replyToId ?? "",
      Number(t.createdAt?.seconds ?? 0n) * 1000 + (t.createdAt?.nanos ?? 0) / 1e6,
    ]),
  };
}

export function fromGpb(r: GpbResponse): View {
  return {
    nextCursor: r.getNextCursor(),
    tweets: r.getTweetsList().map((t) => [
      t.getId(),
      t.getText(),
      t.getAuthor()?.getUsername() ?? "",
      String(t.getAuthor()?.getFollowersCount() ?? 0),
      String(t.getMetrics()?.getLikeCount() ?? 0),
      t.getReplyToId(),
      (t.getCreatedAt()?.getSeconds() ?? 0) * 1000 + (t.getCreatedAt()?.getNanos() ?? 0) / 1e6,
    ]),
  };
}

// Cheap per-call touch of a decoded response, so the work cannot be optimized away.
export const touch = (v: { tweets: unknown[]; nextCursor: string }) => v.tweets.length + v.nextCursor.length;

export function fromPbTs(r: PbTsResponse): View {
  return {
    nextCursor: r.nextCursor,
    tweets: r.tweets.map((t) => [
      t.id,
      t.text,
      t.author?.username ?? "",
      String(t.author?.followersCount ?? 0n),
      String(t.metrics?.likeCount ?? 0n),
      t.replyToId ?? "",
      Number(t.createdAt?.seconds ?? 0n) * 1000 + (t.createdAt?.nanos ?? 0) / 1e6,
    ]),
  };
}
