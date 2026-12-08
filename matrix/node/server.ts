import cluster from 'node:cluster'
import { readFileSync } from 'node:fs'
import { readFile, realpath } from 'node:fs/promises'
import { createServer, type IncomingMessage, type ServerResponse } from 'node:http'
import { extname, join, resolve, sep } from 'node:path'
import { parseArgs } from 'node:util'
import { serveTimelineRpc, type GetTimelineResponse, type TimelineServer } from './gen/timeline.gen'

const { values } = parseArgs({
  options: {
    addr: { type: 'string', default: '127.0.0.1:4260' },
    threads: { type: 'string', default: '1' },
    fixture: { type: 'string', default: new URL('../../../web/fixture/response.json', import.meta.url).pathname },
    static: { type: 'string', default: '' },
  },
  strict: true,
})

// Same prefix and headers as internal/server/serve.Static in the Go host.
const STATIC_PREFIX = '/bench/'
const STATIC_HEADERS = {
  'cross-origin-opener-policy': 'same-origin',
  'cross-origin-embedder-policy': 'require-corp',
  'cross-origin-resource-policy': 'same-origin',
}
const CONTENT_TYPES: Record<string, string> = {
  html: 'text/html; charset=utf-8',
  js: 'text/javascript; charset=utf-8',
  mjs: 'text/javascript; charset=utf-8',
  json: 'application/json',
  css: 'text/css; charset=utf-8',
  wasm: 'application/wasm',
  svg: 'image/svg+xml',
  txt: 'text/plain; charset=utf-8',
}
const staticDir = values.static ? resolve(values.static) : ''

const threads = Number(values.threads)
if (!Number.isInteger(threads) || threads < 1) throw new Error(`--threads must be a positive integer, got ${values.threads}`)

const addrSplit = values.addr.lastIndexOf(':')
const host = values.addr.slice(0, addrSplit)
const port = Number(values.addr.slice(addrSplit + 1))

if (cluster.isPrimary && threads > 1) {
  let listening = 0
  for (let i = 0; i < threads; i++) cluster.fork()
  cluster.on('listening', () => {
    if (++listening === threads) console.log(`ready ${values.addr} threads=${threads}`)
  })
  cluster.on('exit', (worker, code, signal) => {
    console.error(`worker ${worker.process.pid} exited (code=${code}, signal=${signal}), stopping`)
    process.exit(1)
  })
} else {
  startWorker()
}

function startWorker(): void {
  const fixture = JSON.parse(readFileSync(values.fixture, 'utf8')) as GetTimelineResponse

  const service: TimelineServer<unknown> = {
    async getTimeline() {
      return fixture
    },
    async streamTimeline() {
      throw new Error('StreamTimeline is not part of the benchmark')
    },
  }

  const server = createServer(async (req, res) => {
    try {
      const pathname = (req.url ?? '/').split('?')[0]
      if (staticDir && pathname.startsWith(STATIC_PREFIX)) return await serveStatic(req, res, pathname.slice(STATIC_PREFIX.length))
      const webRes = (await serveTimelineRpc(service, undefined, await toWebRequest(req))) ?? new Response('not found', { status: 404 })
      await writeWebResponse(res, webRes)
    } catch {
      if (!res.headersSent) res.writeHead(500)
      res.end()
    }
  })
  server.listen(port, host)

  // Exit with the primary so no worker is left holding the port.
  if (cluster.isWorker) process.on('disconnect', () => process.exit(0))
}

// Refuses empty, "." and ".." segments; a trailing slash serves index.html.
async function serveStatic(req: IncomingMessage, res: ServerResponse, rel: string): Promise<void> {
  if (req.method !== 'GET' && req.method !== 'HEAD') return sendStatic(res, 405, 'text/plain; charset=utf-8', 'method not allowed')
  const parts = (rel === '' || rel.endsWith('/') ? `${rel}index.html` : rel).split('/')
  if (parts.some((p) => p === '' || p === '.' || p === '..')) return sendStatic(res, 404, 'text/plain; charset=utf-8', 'not found')
  const file = join(staticDir, ...parts)
  try {
    // A symlink inside the root must not lead out of it.
    const real = await realpath(file)
    if (!real.startsWith((await realpath(staticDir)) + sep)) return sendStatic(res, 404, 'text/plain; charset=utf-8', 'not found')
    const body = await readFile(real)
    sendStatic(res, 200, CONTENT_TYPES[extname(file).slice(1)] ?? 'application/octet-stream', body)
  } catch {
    sendStatic(res, 404, 'text/plain; charset=utf-8', 'not found')
  }
}

function sendStatic(res: ServerResponse, status: number, contentType: string, body: string | Buffer): void {
  res.writeHead(status, { ...STATIC_HEADERS, 'content-type': contentType, 'content-length': Buffer.byteLength(body) })
  res.end(body)
}

async function toWebRequest(req: IncomingMessage): Promise<Request> {
  const headers = new Headers()
  for (const [name, value] of Object.entries(req.headers)) {
    if (value === undefined) continue
    for (const v of Array.isArray(value) ? value : [value]) headers.append(name, v)
  }
  const method = req.method ?? 'GET'
  const chunks: Buffer[] = []
  if (method !== 'GET' && method !== 'HEAD') for await (const chunk of req) chunks.push(chunk as Buffer)
  return new Request(`http://${req.headers.host ?? host}${req.url ?? '/'}`, {
    method,
    headers,
    body: chunks.length ? Buffer.concat(chunks) : undefined,
  })
}

async function writeWebResponse(res: ServerResponse, webRes: Response): Promise<void> {
  const headers: Record<string, string> = {}
  webRes.headers.forEach((value, name) => {
    headers[name] = value
  })
  res.writeHead(webRes.status, headers)
  if (webRes.body) for await (const chunk of webRes.body) res.write(chunk)
  res.end()
}
