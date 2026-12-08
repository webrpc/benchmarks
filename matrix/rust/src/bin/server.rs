use std::net::SocketAddr;
use std::path::PathBuf;
use std::sync::Arc;

use hyper::server::conn::http1;
use hyper_util::rt::TokioIo;
use hyper_util::service::TowerToHyperService;
use tokio::net::TcpListener;
use webrpc_matrix::timeline::{RequestContext, Timeline, TimelineRequest, TimelineServer, TimelineStreamTimelineWriter, Tweet, WebrpcError};
use webrpc_matrix::{FIXTURE_DIR, flags, load_response};

struct Host {
    tweets: Arc<Vec<Tweet>>,
    cursor: String,
}

impl Timeline for Host {
    async fn get_timeline(&self, _ctx: &RequestContext, _req: TimelineRequest) -> Result<(Vec<Tweet>, String), WebrpcError> {
        Ok((self.tweets.as_ref().clone(), self.cursor.clone()))
    }

    async fn stream_timeline(&self, _ctx: &RequestContext, _req: TimelineRequest, _stream: TimelineStreamTimelineWriter) -> Result<(), WebrpcError> {
        // Not measured by the matrix; the Go host answers the same way.
        Err(WebrpcError::WEBRPC_INTERNAL_ERROR)
    }
}

fn main() {
    let f = flags();
    let addr: SocketAddr = f.get("addr").map_or("127.0.0.1:4250", String::as_str).parse().expect("--addr host:port");
    let threads: usize = f.get("threads").map_or_else(
        || std::thread::available_parallelism().map_or(1, |n| n.get()),
        |v| v.parse().expect("--threads N"),
    );
    let fixture = f.get("fixture").map_or_else(|| PathBuf::from(FIXTURE_DIR).join("response.json"), PathBuf::from);
    let (tweets, cursor) = load_response(&fixture).unwrap_or_else(|e| panic!("load {}: {e}", fixture.display()));
    let server = TimelineServer::new(Host { tweets: Arc::new(tweets), cursor });

    let rt = tokio::runtime::Builder::new_multi_thread()
        .worker_threads(threads)
        .enable_all()
        .build()
        .expect("tokio runtime");
    rt.block_on(serve(addr, server)).expect("serve");
}

async fn serve(addr: SocketAddr, server: TimelineServer<Host>) -> std::io::Result<()> {
    let listener = TcpListener::bind(addr).await?;
    loop {
        let (stream, _) = listener.accept().await?;
        stream.set_nodelay(true)?;
        let svc = TowerToHyperService::new(server.clone());
        tokio::spawn(async move {
            let _ = http1::Builder::new().serve_connection(TokioIo::new(stream), svc).await;
        });
    }
}
