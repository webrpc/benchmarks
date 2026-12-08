//! Hand-written glue around the generated webrpc code: the fixture loader and
//! the flag parser shared by the `server` and `client` bins.

#[rustfmt::skip]
#[path = "timeline.gen.rs"]
pub mod timeline;

use std::collections::HashMap;
use std::error::Error;
use std::path::Path;

use serde::Deserialize;
use timeline::{Tweet, TimelineRequest};

/// Shared fixtures, relative to this crate so the bins run from any directory.
pub const FIXTURE_DIR: &str = concat!(env!("CARGO_MANIFEST_DIR"), "/../../web/fixture");

#[derive(Deserialize)]
#[serde(rename_all = "camelCase")]
struct FixtureResponse {
    tweets: Vec<Tweet>,
    next_cursor: String,
}

/// Decodes `response.json` into the generated `GetTimeline` return values.
pub fn load_response(path: &Path) -> Result<(Vec<Tweet>, String), Box<dyn Error>> {
    let r: FixtureResponse = serde_json::from_slice(&std::fs::read(path)?)?;
    Ok((r.tweets, r.next_cursor))
}

/// Decodes `request.json` into the generated `TimelineRequest`.
pub fn load_request(path: &Path) -> Result<TimelineRequest, Box<dyn Error>> {
    Ok(serde_json::from_slice(&std::fs::read(path)?)?)
}

/// Parses `--name value` pairs from the command line.
pub fn flags() -> HashMap<String, String> {
    let mut out = HashMap::new();
    let mut args = std::env::args().skip(1);
    while let Some(key) = args.next() {
        let Some(name) = key.strip_prefix("--") else {
            eprintln!("unexpected argument {key}");
            std::process::exit(2);
        };
        let Some(value) = args.next() else {
            eprintln!("--{name} needs a value");
            std::process::exit(2);
        };
        out.insert(name.to_string(), value);
    }
    out
}
