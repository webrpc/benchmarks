// Canonical, format-independent view of a decoded response; used to prove every client decodes the same data.
export interface View {
  nextCursor: string;
  // [id, text, author.username, followersCount, likeCount, replyToId or "", createdAt as epoch ms]
  tweets: [string, string, string, string, string, string, number][];
}

export interface BenchClient {
  // Sends the fixture request; resolves after the response is fully decoded into the client's typed object.
  // Aborting the signal must reject the call and cancel the request where the client supports it.
  call(signal?: AbortSignal): Promise<void>;
  // Untimed: one call, decoded response normalized to a View. Used only for validation.
  view(): Promise<View>;
}

// Each client module default-exports one of these; baseUrl is the API origin.
export type CreateClient = (baseUrl: string) => Promise<BenchClient> | BenchClient;

export interface WarmupOptions {
  calls: number;
  // Pass the concurrency that will be measured, so every connection exists before timing starts.
  concurrency: number;
}

export interface WarmupResult {
  calls: number;
  errors: number;
}

export interface MaxOptions {
  durationMs: number;
  // On HTTP/1.1 Chromium opens at most 6 connections per host; concurrency above 6 queues in the browser.
  concurrency: number;
  // Per-call timeout; a timed-out call is aborted and counted in timedOut.
  callTimeoutMs?: number;
}

export interface MaxResult {
  // Calls completed successfully before the window closed.
  calls: number;
  errors: number;
  timedOut: number;
  // Calls that finished after the window closed; not counted in calls.
  late: number;
  // The measured window, durationMs: only completions inside it count.
  elapsedMs: number;
  concurrency: number;
  failed: boolean;
}

export interface RateOptions {
  durationMs: number;
  ratePerSec: number;
  // After the last call starts, wait this long for outstanding calls, then abort them.
  drainTimeoutMs?: number;
}

export interface Percentiles {
  p50: number;
  p99: number;
  max: number;
}

export interface RateResult {
  scheduled: number;
  completed: number;
  // Aborted at the drain timeout. Any timedOut makes the run failed.
  timedOut: number;
  errors: number;
  failed: boolean;
  // Latency from the intended start: includes any delay the page added before starting the call.
  latenciesMs: number[];
  // Latency from the instant the call actually started in the page.
  latenciesFromActualMs: number[];
  // The Worker's tick time (stamped in the Worker) minus the intended start: how well the schedule kept time.
  dispatchLagMs: Percentiles;
  // The page receiving the tick minus the Worker's stamp: main-thread delay, which stays in the latency.
  deliveryLagMs: Percentiles;
  // completed / (last completion - first intended start), per second.
  achievedRate: number;
  elapsedMs: number;
}

export interface Stat {
  medianUs: number;
  minUs: number;
  maxUs: number;
  samplesUs: number[];
  // Operations per timed batch.
  batchSize: number;
}

export interface CodecOp {
  encode: Stat;
  decode: Stat;
  // What decode returns: a plain JSON object (JSON.parse) or a typed message class instance.
  decodeReturns: "plain-object" | "typed-message";
}

export interface CodecOptions {
  warmupMs?: number;
  rounds?: number;
  minBatchMs?: number;
  // Seeds the per-round shuffle; defaults to a random value, always recorded in the result.
  seed?: number;
}

export interface CodecResult {
  crossOriginIsolated: boolean;
  seed: number;
  userAgent: string;
  chromiumVersion: string;
  // States which ops decode to plain objects and which to typed messages, so readers compare like with like.
  typedDecodeNote: string;
  rounds: number;
  warmupMs: number;
  minBatchMs: number;
  // Batches below minBatchMs; 0 on a healthy run.
  shortBatches: number;
  ops: Record<string, CodecOp>;
}

export interface Validation {
  got: View;
  want: View;
}

export interface Bench {
  ready: Promise<void>;
  warmup?(o: WarmupOptions): Promise<WarmupResult>;
  runMax?(o: MaxOptions): Promise<MaxResult>;
  runRate?(o: RateOptions): Promise<RateResult>;
  runCodec?(o?: CodecOptions): Promise<CodecResult>;
  // One untimed call; returns the decoded response and the expected fixture view for comparison.
  validate?(): Promise<Validation>;
  // First error message seen, for diagnosing failed runs.
  lastError?: string;
}

declare global {
  interface Window {
    bench: Bench;
  }
}
