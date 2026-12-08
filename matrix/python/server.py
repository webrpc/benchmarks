"""Python host for the webrpc Timeline service: the generated asgi_app under uvicorn."""

from __future__ import annotations

import argparse
import json
import os
from collections.abc import AsyncIterator
from pathlib import Path

import uvicorn

from timeline_gen import RequestContext, Tweet, TimelineRequest, TimelineServer, asgi_app

ROOT = Path(__file__).resolve().parents[2]
DEFAULT_FIXTURE = ROOT / "web" / "fixture" / "response.json"
# uvicorn with --workers imports the app by string in each worker, so the path travels by env.
FIXTURE_ENV = "MATRIX_PY_FIXTURE"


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
    return asgi_app(TimelineServer(FixtureTimeline(tweets, data.get("nextCursor", ""))))


def main() -> None:
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--addr", default="127.0.0.1:4270", help="listen host:port")
    parser.add_argument("--threads", type=int, default=1, help="server processes (uvicorn --workers)")
    parser.add_argument("--fixture", default=str(DEFAULT_FIXTURE), help="response JSON loaded at startup")
    args = parser.parse_args()
    if args.threads < 1:
        parser.error("--threads must be at least 1")

    host, _, port = args.addr.rpartition(":")
    os.environ[FIXTURE_ENV] = str(Path(args.fixture).resolve())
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
