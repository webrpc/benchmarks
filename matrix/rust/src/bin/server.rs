use std::convert::Infallible;
use std::future::Future;
use std::net::SocketAddr;
use std::path::{Path, PathBuf};
use std::pin::Pin;
use std::sync::Arc;
use std::task::{Context, Poll};

use bytes::Bytes;
use http::{Request, Response, StatusCode, header};
use http_body_util::combinators::BoxBody;
use http_body_util::{BodyExt, Full};
use hyper::body::Incoming;
use hyper::server::conn::http1;
use hyper_util::rt::TokioIo;
use hyper_util::service::TowerToHyperService;
use tokio::net::TcpListener;
use tower_service::Service;
use webrpc_matrix::timeline::{BoxError, RequestContext, Timeline, TimelineRequest, TimelineServer, TimelineStreamTimelineWriter, Tweet, WebrpcError};
use webrpc_matrix::{FIXTURE_DIR, flags, load_response};

// Same prefix and headers as internal/server/serve.Static in the Go host.
const STATIC_PREFIX: &str = "/bench/";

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

type Body = BoxBody<Bytes, BoxError>;

// Front sends /bench/ to the static directory and everything else to the RPC service.
#[derive(Clone)]
struct Front {
    rpc: TimelineServer<Host>,
    static_dir: Option<Arc<PathBuf>>,
}

impl Service<Request<Incoming>> for Front {
    type Response = Response<Body>;
    type Error = Infallible;
    type Future = Pin<Box<dyn Future<Output = Result<Response<Body>, Infallible>> + Send>>;

    fn poll_ready(&mut self, _cx: &mut Context<'_>) -> Poll<Result<(), Infallible>> {
        Poll::Ready(Ok(()))
    }

    fn call(&mut self, req: Request<Incoming>) -> Self::Future {
        if let (Some(dir), Some(rel)) = (&self.static_dir, req.uri().path().strip_prefix(STATIC_PREFIX)) {
            let res = if matches!(*req.method(), http::Method::GET | http::Method::HEAD) {
                serve_static(dir, rel)
            } else {
                reply(StatusCode::METHOD_NOT_ALLOWED, Vec::from(&b"method not allowed"[..]), "text/plain; charset=utf-8")
            };
            return Box::pin(async move { Ok(res) });
        }
        let mut rpc = self.rpc.clone();
        Box::pin(async move {
            let res = rpc.call(req).await?;
            Ok(res.map(|body| body.map_err(Into::into).boxed()))
        })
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
    let static_dir = f.get("static").map(|d| Arc::new(PathBuf::from(d)));
    let (tweets, cursor) = load_response(&fixture).unwrap_or_else(|e| panic!("load {}: {e}", fixture.display()));
    let front = Front {
        rpc: TimelineServer::new(Host { tweets: Arc::new(tweets), cursor }),
        static_dir,
    };

    let rt = tokio::runtime::Builder::new_multi_thread()
        .worker_threads(threads)
        .enable_all()
        .build()
        .expect("tokio runtime");
    rt.block_on(serve(addr, front)).expect("serve");
}

async fn serve(addr: SocketAddr, front: Front) -> std::io::Result<()> {
    let listener = TcpListener::bind(addr).await?;
    loop {
        let (stream, _) = listener.accept().await?;
        stream.set_nodelay(true)?;
        let svc = TowerToHyperService::new(front.clone());
        tokio::spawn(async move {
            let _ = http1::Builder::new().serve_connection(TokioIo::new(stream), svc).await;
        });
    }
}

// Reads one file under dir. Directories and ".." are refused; a trailing slash serves index.html.
fn serve_static(dir: &Path, rel: &str) -> Response<Body> {
    let rel = if rel.is_empty() || rel.ends_with('/') { format!("{rel}index.html") } else { rel.to_string() };
    let mut path = dir.to_path_buf();
    for part in rel.split('/') {
        match part {
            "" | "." | ".." => return reply(StatusCode::NOT_FOUND, Vec::from(&b"not found"[..]), "text/plain; charset=utf-8"),
            part => path.push(part),
        }
    }
    // A symlink inside dir must not lead out of it.
    let inside = match (path.canonicalize(), dir.canonicalize()) {
        (Ok(p), Ok(d)) => p.starts_with(d),
        _ => false,
    };
    if !inside {
        return reply(StatusCode::NOT_FOUND, Vec::from(&b"not found"[..]), "text/plain; charset=utf-8");
    }
    match std::fs::read(&path) {
        Ok(bytes) => reply(StatusCode::OK, bytes, content_type(&path)),
        Err(_) => reply(StatusCode::NOT_FOUND, Vec::from(&b"not found"[..]), "text/plain; charset=utf-8"),
    }
}

fn reply(status: StatusCode, bytes: Vec<u8>, content_type: &str) -> Response<Body> {
    Response::builder()
        .status(status)
        .header(header::CONTENT_TYPE, content_type)
        .header(header::CONTENT_LENGTH, bytes.len().to_string())
        .header("Cross-Origin-Opener-Policy", "same-origin")
        .header("Cross-Origin-Embedder-Policy", "require-corp")
        .header("Cross-Origin-Resource-Policy", "same-origin")
        .body(Full::new(Bytes::from(bytes)).map_err(|never: Infallible| -> BoxError { match never {} }).boxed())
        .expect("static response")
}

fn content_type(path: &Path) -> &'static str {
    match path.extension().and_then(|e| e.to_str()) {
        Some("html") => "text/html; charset=utf-8",
        Some("js" | "mjs") => "text/javascript; charset=utf-8",
        Some("json") => "application/json",
        Some("css") => "text/css; charset=utf-8",
        Some("wasm") => "application/wasm",
        Some("svg") => "image/svg+xml",
        Some("txt") => "text/plain; charset=utf-8",
        _ => "application/octet-stream",
    }
}
