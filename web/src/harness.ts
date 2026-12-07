import type {
  Bench,
  BenchClient,
  CreateClient,
  MaxOptions,
  MaxResult,
  Percentiles,
  RateOptions,
  RateResult,
  Validation,
  WarmupOptions,
  WarmupResult,
} from "./types";
import { baseUrl, requireIsolation, text } from "./fixture";
import { fromJson } from "./view";

const timeoutReason = new DOMException("call timed out", "TimeoutError");

function percentiles(values: number[]): Percentiles {
  if (!values.length) return { p50: 0, p99: 0, max: 0 };
  const s = [...values].sort((a, b) => a - b);
  const at = (p: number) => s[Math.min(s.length - 1, Math.floor((p / 100) * s.length))];
  return { p50: at(50), p99: at(99), max: s[s.length - 1] };
}

// The schedule runs in a Worker so the page's main thread is never busy-waiting: a spinning page would
// delay its own response handling and charge that delay to the contender as latency. The worker sleeps
// to a short lead before each deadline and spins only for the rest. Timers can wake late (tens of ms on a
// busy or power-managed host), so the lead is 1 ms plus 1.5x the worst recent overshoot, up to 25 ms:
// on a quiet host that is a ~1 ms spin, on a noisy one the worker spins more, never the page.
const workerSource = `
let stopped = false;
const overshoots = [];
let lead = 1;
const sleep = async (ms) => {
  const t0 = performance.now();
  await new Promise((r) => setTimeout(r, ms));
  overshoots.push(performance.now() - t0 - ms);
  if (overshoots.length > 16) overshoots.shift();
  lead = Math.min(25, 1 + 1.5 * Math.max(0, ...overshoots));
};
self.onmessage = async (e) => {
  const m = e.data;
  if (m.type === "ping") self.postMessage({ type: "pong", id: m.id, now: performance.now() });
  else if (m.type === "stop") stopped = true;
  else if (m.type === "warm") { for (let i = 0; i < 12; i++) await sleep(1); self.postMessage({ type: "warmed", lead }); }
  else if (m.type === "run") run(m);
};
async function run({ start, interval, total }) {
  for (let i = 0; i < total && !stopped; i++) {
    const t = start + i * interval;
    const wait = t - performance.now() - lead;
    if (wait > 1) await sleep(wait);
    while (performance.now() < t) {}
    self.postMessage({ type: "tick", i, at: performance.now() });
  }
  self.postMessage({ type: "done" });
}
`;

class Scheduler {
  private onPong?: (now: number) => void;
  private onTick?: (i: number, tickAt: number) => void;
  private onDone?: () => void;
  private onWarmed?: () => void;
  // worker clock minus page clock, in ms.
  private offset = 0;

  private constructor(private worker: Worker) {
    worker.onmessage = (e) => {
      const m = e.data;
      if (m.type === "pong") this.onPong?.(m.now);
      else if (m.type === "tick") this.onTick?.(m.i, m.at - this.offset);
      else if (m.type === "done") this.onDone?.();
      else if (m.type === "warmed") this.onWarmed?.();
    };
  }

  static async create(): Promise<Scheduler> {
    const url = URL.createObjectURL(new Blob([workerSource], { type: "text/javascript" }));
    const s = new Scheduler(new Worker(url));
    await s.calibrate();
    // Let the worker learn this host's timer overshoot before the schedule starts.
    await new Promise<void>((resolve) => {
      s.onWarmed = resolve;
      s.worker.postMessage({ type: "warm" });
    });
    URL.revokeObjectURL(url);
    return s;
  }

  // Aligns the worker clock to the page clock with ping round trips, keeping the one with the smallest RTT.
  private async calibrate(): Promise<void> {
    let bestRtt = Infinity;
    for (let id = 0; id < 40; id++) {
      const t0 = performance.now();
      const now = await new Promise<number>((resolve) => {
        this.onPong = resolve;
        this.worker.postMessage({ type: "ping", id });
      });
      const t1 = performance.now();
      if (t1 - t0 < bestRtt) {
        bestRtt = t1 - t0;
        this.offset = now - (t0 + t1) / 2;
      }
    }
  }

  // start is on the page clock. Resolves after the last tick was delivered.
  // onTick gets the tick time the worker stamped, on the page clock.
  run(start: number, interval: number, total: number, onTick: (i: number, tickAt: number) => void): Promise<void> {
    return new Promise((resolve) => {
      this.onTick = onTick;
      this.onDone = resolve;
      this.worker.postMessage({ type: "run", start: start + this.offset, interval, total });
    });
  }

  stop(): void {
    this.worker.terminate();
  }
}

export function install(create: CreateClient): void {
  let client: BenchClient;
  const fail = (e: unknown) => {
    bench.lastError ??= String(e);
  };

  // Rejects when the signal aborts, even if the client cannot cancel its request, so every call settles.
  const callWith = (signal: AbortSignal): Promise<void> =>
    new Promise((resolve, reject) => {
      if (signal.aborted) return reject(signal.reason);
      const onAbort = () => reject(signal.reason);
      signal.addEventListener("abort", onAbort, { once: true });
      client.call(signal).then(resolve, reject).finally(() => signal.removeEventListener("abort", onAbort));
    });

  const bench: Bench = {
    ready: Promise.resolve()
      .then(requireIsolation)
      .then(() => create(baseUrl()))
      .then((c) => {
        client = c;
      }),

    // All workers start their first call in the same tick, so up to `concurrency` connections open together.
    async warmup({ calls, concurrency }: WarmupOptions): Promise<WarmupResult> {
      await bench.ready;
      let left = Math.max(calls, concurrency);
      let done = 0;
      let errors = 0;
      const worker = async () => {
        while (left-- > 0) {
          const ctrl = new AbortController();
          const timer = setTimeout(() => ctrl.abort(timeoutReason), 10_000);
          try {
            await callWith(ctrl.signal);
            done++;
          } catch (e) {
            errors++;
            fail(e);
          } finally {
            clearTimeout(timer);
          }
        }
      };
      await Promise.all(Array.from({ length: concurrency }, worker));
      return { calls: done, errors };
    },

    // Closed loop: `concurrency` calls always in flight. Only completions inside the window count.
    async runMax({ durationMs, concurrency, callTimeoutMs = 10_000 }: MaxOptions): Promise<MaxResult> {
      await bench.ready;
      let calls = 0;
      let errors = 0;
      let timedOut = 0;
      let late = 0;
      const start = performance.now();
      const end = start + durationMs;
      const worker = async () => {
        while (performance.now() < end) {
          const ctrl = new AbortController();
          const timer = setTimeout(() => ctrl.abort(timeoutReason), callTimeoutMs);
          try {
            await callWith(ctrl.signal);
            if (performance.now() <= end) calls++;
            else late++;
          } catch (e) {
            if (ctrl.signal.aborted && ctrl.signal.reason === timeoutReason) timedOut++;
            else errors++;
            fail(e);
          } finally {
            clearTimeout(timer);
          }
        }
      };
      await Promise.all(Array.from({ length: concurrency }, worker));
      return { calls, errors, timedOut, late, elapsedMs: durationMs, concurrency, failed: errors > 0 || timedOut > 0 };
    },

    // Open loop: calls start on a fixed schedule whether or not earlier ones finished. Latency is reported
    // from the intended start (queueing delay is not hidden) and from the actual start, with the dispatch lag.
    async runRate({ durationMs, ratePerSec, drainTimeoutMs = 10_000 }: RateOptions): Promise<RateResult> {
      await bench.ready;
      const interval = 1000 / ratePerSec;
      const scheduled = Math.floor(durationMs / interval);
      const latenciesMs: number[] = [];
      const latenciesFromActualMs: number[] = [];
      const lag: number[] = [];
      const delivery: number[] = [];
      const outstanding = new Set<AbortController>();
      const pending: Promise<void>[] = [];
      let completed = 0;
      let errors = 0;
      let timedOut = 0;
      let lastEnd = 0;

      const sched = await Scheduler.create();
      const start = performance.now() + 50;
      // Ticks are delivered in order before the worker's done message, so pending is final once run resolves.
      await sched.run(start, interval, scheduled, (i, tickAt) => {
        const actual = performance.now();
        const intended = start + i * interval;
        // Dispatch lag is the schedule's own accuracy, stamped in the worker at the tick. Latency still counts
        // from the intended start, so main-thread delivery delay (delivery lag) is charged to the contender.
        lag.push(tickAt - intended);
        delivery.push(actual - tickAt);
        const ctrl = new AbortController();
        outstanding.add(ctrl);
        pending.push(
          callWith(ctrl.signal).then(
            () => {
              const end = performance.now();
              completed++;
              lastEnd = end;
              latenciesMs.push(end - intended);
              latenciesFromActualMs.push(end - actual);
              outstanding.delete(ctrl);
            },
            (e) => {
              if (ctrl.signal.aborted && ctrl.signal.reason === timeoutReason) timedOut++;
              else errors++;
              fail(e);
              outstanding.delete(ctrl);
            },
          ),
        );
      });
      sched.stop();

      const all = Promise.all(pending);
      let timer: ReturnType<typeof setTimeout> | undefined;
      const drained = await Promise.race([
        all.then(() => true),
        new Promise<boolean>((r) => (timer = setTimeout(() => r(false), drainTimeoutMs))),
      ]);
      clearTimeout(timer);
      if (!drained) {
        for (const c of outstanding) c.abort(timeoutReason);
        await all;
      }

      const elapsedMs = completed ? lastEnd - start : 0;
      return {
        scheduled,
        completed,
        timedOut,
        errors,
        failed: timedOut > 0 || errors > 0,
        latenciesMs,
        latenciesFromActualMs,
        dispatchLagMs: percentiles(lag),
        deliveryLagMs: percentiles(delivery),
        achievedRate: elapsedMs ? completed / (elapsedMs / 1000) : 0,
        elapsedMs,
      };
    },

    async validate(): Promise<Validation> {
      await bench.ready;
      const got = await client.view();
      const want = fromJson(JSON.parse(await text("response.json")));
      return { got, want };
    },
  };
  window.bench = bench;
}
