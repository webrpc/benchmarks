// Fixture files are copied next to the page by build.mjs (web/fixture -> dist/fixture).
const get = (name: string) => fetch(new URL(`fixture/${name}`, location.href));

export const text = async (name: string) => (await get(name)).text();
export const bytes = async (name: string) => new Uint8Array(await (await get(name)).arrayBuffer());

// Every response must carry tweets; touching a nested field defeats lazy decoding.
export function check(tweets: number, firstAuthor: string | undefined): void {
  if (tweets === 0 || !firstAuthor) throw new Error(`bad response: ${tweets} tweets, author ${firstAuthor}`);
}

// ?base= points the page at another API origin (e.g. Envoy for grpc-web).
export function baseUrl(): string {
  return new URLSearchParams(location.search).get("base") ?? location.origin;
}
