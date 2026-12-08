use std::collections::BTreeMap;
use std::sync::Arc;
use std::sync::atomic::{AtomicU8, Ordering};
use std::time::{Duration, Instant};

use serde::Serialize;
use tokio::sync::Semaphore;
use tokio::task::JoinSet;
use webrpc_matrix::timeline::{TimelineClient, TimelineRequest};
use webrpc_matrix::{FIXTURE_DIR, flags, load_request};

const WARMUP: u8 = 0;
const MEASURE: u8 = 1;
const DONE: u8 = 2;

#[derive(Default)]
struct Tally {
    requests: u64,
    errors: u64,
    hist: BTreeMap<u64, u64>,
}

#[derive(Serialize)]
struct Report {
    requests: u64,
    errors: u64,
    elapsed_s: f64,
    hist: BTreeMap<u64, u64>,
    cpu_s: f64,
}

/// User+sys CPU seconds this process has used so far.
fn cpu_seconds() -> f64 {
    let mut ru: libc::rusage = unsafe { std::mem::zeroed() };
    if unsafe { libc::getrusage(libc::RUSAGE_SELF, &mut ru) } != 0 {
        return 0.0;
    }
    let tv = |t: libc::timeval| t.tv_sec as f64 + t.tv_usec as f64 / 1e6;
    tv(ru.ru_utime) + tv(ru.ru_stime)
}

/// Keeps two significant digits: 1234 -> 1200, 99 -> 99.
fn bucket(us: u64) -> u64 {
    let mut scale = 1;
    while us / scale >= 100 {
        scale *= 10;
    }
    us / scale * scale
}

fn main() {
    let f = flags();
    let url = f.get("url").expect("--url is required").clone();
    let workers: usize = f.get("workers").map_or(16, |v| v.parse().expect("--workers"));
    let conns: usize = f.get("conns").map_or(workers.min(256), |v| v.parse().expect("--conns"));
    let warmup = Duration::from_millis(f.get("warmup-ms").map_or(2000, |v| v.parse().expect("--warmup-ms")));
    let duration = Duration::from_millis(f.get("duration-ms").map_or(10_000, |v| v.parse().expect("--duration-ms")));
    let threads: usize = f.get("threads").map_or_else(
        || std::thread::available_parallelism().map_or(1, |n| n.get()),
        |v| v.parse().expect("--threads"),
    );
    // --procs is part of the driver protocol. Rust runs one process, so it is ignored.

    let request = load_request(&std::path::Path::new(FIXTURE_DIR).join("request.json")).expect("load request.json");

    let rt = tokio::runtime::Builder::new_multi_thread()
        .worker_threads(threads)
        .enable_all()
        .build()
        .expect("tokio runtime");
    let report = rt.block_on(run(&url, workers, conns, warmup, duration, request));
    println!("{}", serde_json::to_string(&report).expect("json"));
}

async fn run(url: &str, workers: usize, conns: usize, warmup: Duration, duration: Duration, request: TimelineRequest) -> Report {
    let http = reqwest::Client::builder()
        .pool_max_idle_per_host(conns)
        .http1_only()
        .build()
        .expect("reqwest client");
    let client = Arc::new(TimelineClient::new(url, http));
    let request = Arc::new(request);
    // Calls beyond C queue for a free connection, as in the Go driver's MaxConnsPerHost.
    let permits = Arc::new(Semaphore::new(conns));
    let phase = Arc::new(AtomicU8::new(WARMUP));

    let mut tasks = JoinSet::new();
    for _ in 0..workers {
        tasks.spawn(worker(client.clone(), request.clone(), permits.clone(), phase.clone()));
    }
    println!("ready");
    std::io::Write::flush(&mut std::io::stdout()).expect("flush stdout");
    tokio::time::sleep(warmup).await;
    phase.store(MEASURE, Ordering::Relaxed);
    let cpu0 = cpu_seconds();
    println!("start");
    std::io::Write::flush(&mut std::io::stdout()).expect("flush stdout");
    let began = Instant::now();
    tokio::time::sleep(duration).await;
    phase.store(DONE, Ordering::Relaxed);
    let elapsed_s = began.elapsed().as_secs_f64();
    let cpu_s = cpu_seconds() - cpu0;
    println!("end");
    std::io::Write::flush(&mut std::io::stdout()).expect("flush stdout");

    let mut total = Tally::default();
    while let Some(joined) = tasks.join_next().await {
        let t = joined.expect("worker");
        total.requests += t.requests;
        total.errors += t.errors;
        for (k, v) in t.hist {
            *total.hist.entry(k).or_default() += v;
        }
    }
    Report { requests: total.requests, errors: total.errors, elapsed_s, hist: total.hist, cpu_s }
}

async fn worker(
    client: Arc<TimelineClient<reqwest::Client>>,
    request: Arc<TimelineRequest>,
    permits: Arc<Semaphore>,
    phase: Arc<AtomicU8>,
) -> Tally {
    let mut t = Tally::default();
    while phase.load(Ordering::Relaxed) != DONE {
        let begin = Instant::now();
        let permit = permits.acquire().await.expect("semaphore open");
        let res = client.get_timeline(&request).await;
        drop(permit);
        let us = u64::try_from(begin.elapsed().as_micros()).unwrap_or(u64::MAX);
        if phase.load(Ordering::Relaxed) != MEASURE {
            continue;
        }
        t.requests += 1;
        if res.is_ok() {
            *t.hist.entry(bucket(us)).or_default() += 1;
        } else {
            t.errors += 1;
        }
    }
    t
}
