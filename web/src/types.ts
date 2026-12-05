export interface BenchClient {
  // Sends the fixture request; resolves after the response is fully decoded into the client's typed object.
  call(): Promise<void>;
}

// Each client module default-exports one of these; baseUrl is the API origin.
export type CreateClient = (baseUrl: string) => Promise<BenchClient> | BenchClient;

export interface MaxResult {
  calls: number;
  errors: number;
  elapsedMs: number;
}

export interface RateResult {
  latenciesMs: number[];
  errors: number;
  achievedRate: number;
}

export interface CodecOp {
  encodeUsPerOp: number;
  decodeUsPerOp: number;
}

export type CodecResult = Record<string, CodecOp>;

export interface Bench {
  ready: Promise<void>;
  warmup?(o: { calls: number; concurrency: number }): Promise<void>;
  runMax?(o: { durationMs: number; concurrency: number }): Promise<MaxResult>;
  runRate?(o: { durationMs: number; ratePerSec: number }): Promise<RateResult>;
  runCodec?(o: { iterations: number }): Promise<CodecResult>;
  // First error message seen, for diagnosing failed runs.
  lastError?: string;
}

declare global {
  interface Window {
    bench: Bench;
  }
}
