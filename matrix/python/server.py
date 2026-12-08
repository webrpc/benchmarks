"""Python host for the webrpc Timeline service: the generated asgi_app under uvicorn."""

from __future__ import annotations

import argparse
import json
import os
from collections.abc import AsyncIterator, Awaitable, Callable
from pathlib import Path
from typing import Any

import uvicorn

from timeline_gen import RequestContext, Tweet, TimelineRequest, TimelineServer, asgi_app

ROOT = Path(__file__).resolve().parents[2]
DEFAULT_FIXTURE = ROOT / "web" / "fixture" / "response.json"
# uvicorn with --workers imports the app by string in each worker, so the path travels by env.
FIXTURE_ENV = "MATRIX_PY_FIXTURE"
STATIC_ENV = "MATRIX_PY_STATIC"
# Same prefix and headers as internal/server/serve.Static in the Go host.
STATIC_PREFIX = "/bench/"
STATIC_HEADERS = [
    (b"cross-origin-opener-policy", b"same-origin"),
    (b"cross-origin-embedder-policy", b"require-corp"),
    (b"cross-origin-resource-policy", b"same-origin"),
]
CONTENT_TYPES = {
    ".html": "text/html; charset=utf-8",
    ".js": "text/javascript; charset=utf-8",
    ".mjs": "text/javascript; charset=utf-8",
    ".json": "application/json",
    ".css": "text/css; charset=utf-8",
    ".wasm": "application/wasm",
    ".svg": "image/svg+xml",
    ".txt": "text/plain; charset=utf-8",
}


class FixtureTimeline:
    def __init__(self, tweets: list[Tweet], next_cursor: str) -> None:
        self._tweets = tweets
        self._next_cursor = next_cursor

    async def get_timeline(self, ctx: RequestContext, req: TimelineRequest | None) -> tuple[list[Tweet], str]:
        return self._tweets, self._next_cursor

    async def stream_timeline(self, ctx: RequestContext, req: TimelineRequest | None) -> AsyncIterator[Tweet | None]:
        for tweet in self._tweets:
            yield tweet


def create_app():
    data = json.loads(Path(os.environ[FIXTURE_ENV]).read_bytes())
    tweets = [Tweet.from_dict(t) for t in data["tweets"]]
    app = asgi_app(TimelineServer(FixtureTimeline(tweets, data.get("nextCursor", ""))))
    static_dir = os.environ.get(STATIC_ENV, "")
    return with_static(app, Path(static_dir)) if static_dir else app


def with_static(app: Callable[..., Awaitable[Any]], root: Path) -> Callable[..., Awaitable[Any]]:
    root = root.resolve()

    async def wrapped(scope, receive, send):
        if scope["type"] == "http" and scope["path"].startswith(STATIC_PREFIX):
            if scope["method"] not in ("GET", "HEAD"):
                return await send_bytes(send, 405, "text/plain; charset=utf-8", b"method not allowed")
            await serve_static(root, scope["path"][len(STATIC_PREFIX):], send)
            return
        await app(scope, receive, send)

    return wrapped


# Refuses empty, "." and ".." segments; a trailing slash serves index.html.
async def serve_static(root: Path, rel: str, send) -> None:
    parts = (rel + "index.html" if rel == "" or rel.endswith("/") else rel).split("/")
    if any(p in ("", ".", "..") for p in parts):
        return await send_bytes(send, 404, "text/plain; charset=utf-8", b"not found")
    path = root.joinpath(*parts)
    try:
        # A symlink inside root must not lead out of it.
        path = path.resolve(strict=True)
        if not path.is_relative_to(root):
            raise OSError
        body = path.read_bytes()
    except OSError:
        return await send_bytes(send, 404, "text/plain; charset=utf-8", b"not found")
    await send_bytes(send, 200, CONTENT_TYPES.get(path.suffix, "application/octet-stream"), body)


async def send_bytes(send, status: int, content_type: str, body: bytes) -> None:
    headers = [(b"content-type", content_type.encode()), (b"content-length", str(len(body)).encode()), *STATIC_HEADERS]
    await send({"type": "http.response.start", "status": status, "headers": headers})
    await send({"type": "http.response.body", "body": body})


def main() -> None:
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--addr", default="127.0.0.1:4270", help="listen host:port")
    parser.add_argument("--threads", type=int, default=1, help="server processes (uvicorn --workers)")
    parser.add_argument("--fixture", default=str(DEFAULT_FIXTURE), help="response JSON loaded at startup")
    parser.add_argument("--static", default="", help="directory served under /bench/ with COOP/COEP")
    args = parser.parse_args()
    if args.threads < 1:
        parser.error("--threads must be at least 1")

    host, _, port = args.addr.rpartition(":")
    os.environ[FIXTURE_ENV] = str(Path(args.fixture).resolve())
    os.environ[STATIC_ENV] = str(Path(args.static).resolve()) if args.static else ""
    uvicorn.run(
        "server:create_app",
        factory=True,
        host=host,
        port=int(port),
        workers=args.threads,
        loop="uvloop",
        http="httptools",
        access_log=False,
        log_level="warning",
    )


if __name__ == "__main__":
    main()
