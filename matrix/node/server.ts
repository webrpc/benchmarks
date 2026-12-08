import cluster from 'node:cluster'
import { readFileSync } from 'node:fs'
import { createServer, type IncomingMessage, type ServerResponse } from 'node:http'
import { parseArgs } from 'node:util'
import { serveTimelineRpc, type GetTimelineResponse, type TimelineServer } from './gen/timeline.gen'

const { values } = parseArgs({
  options: {
    addr: { type: 'string', default: '127.0.0.1:4260' },
    threads: { type: 'string', default: '1' },
    fixture: { type: 'string', default: new URL('../../../web/fixture/response.json', import.meta.url).pathname },
  },
  strict: true,
})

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
