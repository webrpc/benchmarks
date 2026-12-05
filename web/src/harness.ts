import type { Bench, BenchClient, CreateClient, MaxResult, RateResult } from "./types";
import { baseUrl } from "./fixture";

const sleep = (ms: number) => new Promise<void>((r) => setTimeout(r, ms));

// Yields without setTimeout's 4 ms clamp on nested timers.
const channel = new MessageChannel();
const yieldNow = () =>
  new Promise<void>((r) => {
    channel.port1.onmessage = () => r();
    channel.port2.postMessage(0);
  });

// Timers overshoot by milliseconds; sleep most of the wait, then spin on yields to land on the intended time.
async function waitUntil(t: number): Promise<void> {
  const wait = t - performance.now();
  if (wait > 6) await sleep(wait - 5);
  while (performance.now() < t) await yieldNow();
}

export function install(create: CreateClient): void {
  let client: BenchClient;
  const bench: Bench = {
    ready: Promise.resolve(create(baseUrl())).then((c) => {
      client = c;
    }),

    async warmup({ calls, concurrency }) {
      await bench.ready;
      let left = calls;
      const worker = async () => {
        while (left-- > 0) await client.call();
      };
      await Promise.all(Array.from({ length: concurrency }, worker));
    },

    async runMax({ durationMs, concurrency }): Promise<MaxResult> {
      await bench.ready;
      let calls = 0;
      let errors = 0;
      const start = performance.now();
      const end = start + durationMs;
      const worker = async () => {
        while (performance.now() < end) {
          try {
            await client.call();
            calls++;
          } catch (e) {
            errors++;
            bench.lastError ??= String(e);
          }
        }
      };
      await Promise.all(Array.from({ length: concurrency }, worker));
      return { calls, errors, elapsedMs: performance.now() - start };
    },

    // Open loop: calls start on a fixed schedule whether or not earlier ones finished,
    // and latency counts from the intended start, so queueing delay is not hidden.
    async runRate({ durationMs, ratePerSec }): Promise<RateResult> {
      await bench.ready;
      const interval = 1000 / ratePerSec;
      const total = Math.floor(durationMs / interval);
      const latenciesMs: number[] = [];
      let errors = 0;
      const pending: Promise<void>[] = [];
      const start = performance.now();
      for (let i = 0; i < total; i++) {
        const intended = start + i * interval;
        await waitUntil(intended);
        pending.push(
          client.call().then(
            () => void latenciesMs.push(performance.now() - intended),
            (e) => {
              errors++;
              bench.lastError ??= String(e);
            },
          ),
        );
      }
      const scheduleEnd = performance.now();
      // A hung call must not hang the run.
      await Promise.race([Promise.allSettled(pending), sleep(10_000)]);
      return { latenciesMs, errors, achievedRate: (latenciesMs.length + errors) / ((scheduleEnd - start) / 1000) };
    },
  };
  window.bench = bench;
}
