import * as jspb from 'google-protobuf'

import * as google_api_annotations_pb from './google/api/annotations_pb'; // proto import: "google/api/annotations.proto"
import * as google_protobuf_timestamp_pb from 'google-protobuf/google/protobuf/timestamp_pb'; // proto import: "google/protobuf/timestamp.proto"


export class User extends jspb.Message {
  getId(): string;
  setId(value: string): User;

  getUsername(): string;
  setUsername(value: string): User;

  getName(): string;
  setName(value: string): User;

  getDescription(): string;
  setDescription(value: string): User;

  getProfileImageUrl(): string;
  setProfileImageUrl(value: string): User;

  getVerified(): boolean;
  setVerified(value: boolean): User;

  getFollowersCount(): number;
  setFollowersCount(value: number): User;

  getFollowingCount(): number;
  setFollowingCount(value: number): User;

  getCreatedAt(): google_protobuf_timestamp_pb.Timestamp | undefined;
  setCreatedAt(value?: google_protobuf_timestamp_pb.Timestamp): User;
  hasCreatedAt(): boolean;
  clearCreatedAt(): User;

  serializeBinary(): Uint8Array;
  toObject(includeInstance?: boolean): User.AsObject;
  static toObject(includeInstance: boolean, msg: User): User.AsObject;
  static serializeBinaryToWriter(message: User, writer: jspb.BinaryWriter): void;
  static deserializeBinary(bytes: Uint8Array): User;
  static deserializeBinaryFromReader(message: User, reader: jspb.BinaryReader): User;
}

export namespace User {
  export type AsObject = {
    id: string,
    username: string,
    name: string,
    description: string,
    profileImageUrl: string,
    verified: boolean,
    followersCount: number,
    followingCount: number,
    createdAt?: google_protobuf_timestamp_pb.Timestamp.AsObject,
  }
}

export class Metrics extends jspb.Message {
  getRetweetCount(): number;
  setRetweetCount(value: number): Metrics;

  getReplyCount(): number;
  setReplyCount(value: number): Metrics;

  getLikeCount(): number;
  setLikeCount(value: number): Metrics;

  getQuoteCount(): number;
  setQuoteCount(value: number): Metrics;

  getImpressionCount(): number;
  setImpressionCount(value: number): Metrics;

  serializeBinary(): Uint8Array;
  toObject(includeInstance?: boolean): Metrics.AsObject;
  static toObject(includeInstance: boolean, msg: Metrics): Metrics.AsObject;
  static serializeBinaryToWriter(message: Metrics, writer: jspb.BinaryWriter): void;
  static deserializeBinary(bytes: Uint8Array): Metrics;
  static deserializeBinaryFromReader(message: Metrics, reader: jspb.BinaryReader): Metrics;
}

export namespace Metrics {
  export type AsObject = {
    retweetCount: number,
    replyCount: number,
    likeCount: number,
    quoteCount: number,
    impressionCount: number,
  }
}

export class Entities extends jspb.Message {
  getHashtagsList(): Array<string>;
  setHashtagsList(value: Array<string>): Entities;
  clearHashtagsList(): Entities;
  addHashtags(value: string, index?: number): Entities;

  getMentionsList(): Array<string>;
  setMentionsList(value: Array<string>): Entities;
  clearMentionsList(): Entities;
  addMentions(value: string, index?: number): Entities;

  getUrlsList(): Array<string>;
  setUrlsList(value: Array<string>): Entities;
  clearUrlsList(): Entities;
  addUrls(value: string, index?: number): Entities;

  serializeBinary(): Uint8Array;
  toObject(includeInstance?: boolean): Entities.AsObject;
  static toObject(includeInstance: boolean, msg: Entities): Entities.AsObject;
  static serializeBinaryToWriter(message: Entities, writer: jspb.BinaryWriter): void;
  static deserializeBinary(bytes: Uint8Array): Entities;
  static deserializeBinaryFromReader(message: Entities, reader: jspb.BinaryReader): Entities;
}

export namespace Entities {
  export type AsObject = {
    hashtagsList: Array<string>,
    mentionsList: Array<string>,
    urlsList: Array<string>,
  }
}

export class Tweet extends jspb.Message {
  getId(): string;
  setId(value: string): Tweet;

  getText(): string;
  setText(value: string): Tweet;

  getLang(): string;
  setLang(value: string): Tweet;

  getCreatedAt(): google_protobuf_timestamp_pb.Timestamp | undefined;
  setCreatedAt(value?: google_protobuf_timestamp_pb.Timestamp): Tweet;
  hasCreatedAt(): boolean;
  clearCreatedAt(): Tweet;

  getAuthor(): User | undefined;
  setAuthor(value?: User): Tweet;
  hasAuthor(): boolean;
  clearAuthor(): Tweet;

  getMetrics(): Metrics | undefined;
  setMetrics(value?: Metrics): Tweet;
  hasMetrics(): boolean;
  clearMetrics(): Tweet;

  getEntities(): Entities | undefined;
  setEntities(value?: Entities): Tweet;
  hasEntities(): boolean;
  clearEntities(): Tweet;

  getMediaUrlsList(): Array<string>;
  setMediaUrlsList(value: Array<string>): Tweet;
  clearMediaUrlsList(): Tweet;
  addMediaUrls(value: string, index?: number): Tweet;

  getReplyToId(): string;
  setReplyToId(value: string): Tweet;
  hasReplyToId(): boolean;
  clearReplyToId(): Tweet;

  serializeBinary(): Uint8Array;
  toObject(includeInstance?: boolean): Tweet.AsObject;
  static toObject(includeInstance: boolean, msg: Tweet): Tweet.AsObject;
  static serializeBinaryToWriter(message: Tweet, writer: jspb.BinaryWriter): void;
  static deserializeBinary(bytes: Uint8Array): Tweet;
  static deserializeBinaryFromReader(message: Tweet, reader: jspb.BinaryReader): Tweet;
}

export namespace Tweet {
  export type AsObject = {
    id: string,
    text: string,
    lang: string,
    createdAt?: google_protobuf_timestamp_pb.Timestamp.AsObject,
    author?: User.AsObject,
    metrics?: Metrics.AsObject,
    entities?: Entities.AsObject,
    mediaUrlsList: Array<string>,
    replyToId?: string,
  }

  export enum ReplyToIdCase { 
    _REPLY_TO_ID_NOT_SET = 0,
    REPLY_TO_ID = 9,
  }
}

export class TimelineRequest extends jspb.Message {
  getUserId(): string;
  setUserId(value: string): TimelineRequest;

  getCursor(): string;
  setCursor(value: string): TimelineRequest;

  getLimit(): number;
  setLimit(value: number): TimelineRequest;

  getExcludeReplies(): boolean;
  setExcludeReplies(value: boolean): TimelineRequest;

  getSeenIdsList(): Array<string>;
  setSeenIdsList(value: Array<string>): TimelineRequest;
  clearSeenIdsList(): TimelineRequest;
  addSeenIds(value: string, index?: number): TimelineRequest;

  serializeBinary(): Uint8Array;
  toObject(includeInstance?: boolean): TimelineRequest.AsObject;
  static toObject(includeInstance: boolean, msg: TimelineRequest): TimelineRequest.AsObject;
  static serializeBinaryToWriter(message: TimelineRequest, writer: jspb.BinaryWriter): void;
  static deserializeBinary(bytes: Uint8Array): TimelineRequest;
  static deserializeBinaryFromReader(message: TimelineRequest, reader: jspb.BinaryReader): TimelineRequest;
}

export namespace TimelineRequest {
  export type AsObject = {
    userId: string,
    cursor: string,
    limit: number,
    excludeReplies: boolean,
    seenIdsList: Array<string>,
  }
}

export class TimelineResponse extends jspb.Message {
  getTweetsList(): Array<Tweet>;
  setTweetsList(value: Array<Tweet>): TimelineResponse;
  clearTweetsList(): TimelineResponse;
  addTweets(value?: Tweet, index?: number): Tweet;

  getNextCursor(): string;
  setNextCursor(value: string): TimelineResponse;

  serializeBinary(): Uint8Array;
  toObject(includeInstance?: boolean): TimelineResponse.AsObject;
  static toObject(includeInstance: boolean, msg: TimelineResponse): TimelineResponse.AsObject;
  static serializeBinaryToWriter(message: TimelineResponse, writer: jspb.BinaryWriter): void;
  static deserializeBinary(bytes: Uint8Array): TimelineResponse;
  static deserializeBinaryFromReader(message: TimelineResponse, reader: jspb.BinaryReader): TimelineResponse;
}

export namespace TimelineResponse {
  export type AsObject = {
    tweetsList: Array<Tweet.AsObject>,
    nextCursor: string,
  }
}

export class StreamTimelineResponse extends jspb.Message {
  getTweet(): Tweet | undefined;
  setTweet(value?: Tweet): StreamTimelineResponse;
  hasTweet(): boolean;
  clearTweet(): StreamTimelineResponse;

  serializeBinary(): Uint8Array;
  toObject(includeInstance?: boolean): StreamTimelineResponse.AsObject;
  static toObject(includeInstance: boolean, msg: StreamTimelineResponse): StreamTimelineResponse.AsObject;
  static serializeBinaryToWriter(message: StreamTimelineResponse, writer: jspb.BinaryWriter): void;
  static deserializeBinary(bytes: Uint8Array): StreamTimelineResponse;
  static deserializeBinaryFromReader(message: StreamTimelineResponse, reader: jspb.BinaryReader): StreamTimelineResponse;
}

export namespace StreamTimelineResponse {
  export type AsObject = {
    tweet?: Tweet.AsObject,
  }
}

