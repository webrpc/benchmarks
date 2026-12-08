import { fork, type ChildProcess } from 'node:child_process'
import { readFileSync } from 'node:fs'
import { fileURLToPath } from 'node:url'
import { parseArgs } from 'node:util'
import { Agent, fetch as undiciFetch } from 'undici'
import { Timeline, type Fetch, type GetTimelineRequest, type TimelineRequest } from './gen/timeline.gen'

const { values } = parseArgs({
  options: {
    url: { type: 'string' },
    workers: { type: 'string', default: '16' },
    conns: { type: 'string' },
    procs: { type: 'string', default: '1' },
    'warmup-ms': { type: 'string', default: '2000' },
    'duration-ms': { type: 'string', default: '10000' },
    child: { type: 'boolean', default: false },
  },
  strict: true,
})

const workers = Number(values.workers)
const conns = Number(values.conns ?? Math.min(workers, 256))
const requestedProcs = Number(values.procs)
const warmupMs = Number(values['warmup-ms'])
const durationMs = Number(values['duration-ms'])
const requestFixture = new URL('../../../web/fixture/request.json', import.meta.url)

if (values.child) runChild()
else await runParent()

type ChildMsg =
  | { type: 'ready' }
  | { type: 'start' }
  | { type: 'end'; requests: number; errors: number; elapsed_s: number; hist: Record<string, number>; cpu_s: number }

async function runParent(): Promise<void> {
  if (!values.url) throw new Error('--url is required')
  for (const [name, n] of [['--workers', workers], ['--conns', conns], ['--procs', requestedProcs]] as const) {
    if (!Number.isInteger(n) || n < 1) throw new Error(`${name} must be a positive integer`)
  }
  // Fewer calls in flight than processes: run one process per call.
  const procs = Math.min(requestedProcs, workers, conns)

  const self = fileURLToPath(import.meta.url)
  const children: ChildProcess[] = []
  for (let i = 0; i < procs; i++) {
    const args = [
      '--child',
      '--url', values.url,
      '--workers', String(share(workers, procs, i)),
      '--conns', String(share(conns, procs, i)),
      '--warmup-ms', String(warmupMs),
      '--duration-ms', String(durationMs),
    ]
    children.push(fork(self, args, { stdio: ['inherit', 'inherit', 'inherit', 'ipc'] }))
  }

  const waitFor = <T extends ChildMsg['type']>(type: T) => Promise.all(children.map((child, i) => new Promise<Extract<ChildMsg, { type: T }>>((resolve, reject) => {
    child.once('exit', (code) => reject(new Error(`driver process ${i} exited (code=${code}) before ${type}`)))
    child.on('message', function onMsg(msg: ChildMsg) {
      if (msg.type !== type) return
      child.off('message', onMsg)
      resolve(msg as Extract<ChildMsg, { type: T }>)
    })
  })))

  try {
    await waitFor('ready')
    console.log('ready')
    const started = waitFor('start')
    for (const child of children) child.send({ type: 'go' })
    await started
    const cpu0 = process.cpuUsage()
    console.log('start')
    const results = await waitFor('end')
    const parentCpuS = cpuSeconds(process.cpuUsage(cpu0))
    console.log('end')
    console.log(JSON.stringify(merge(results, parentCpuS)))
  } catch (err) {
    for (const child of children) child.kill()
    console.error(`client: ${(err as Error).message}`)
    process.exit(1)
  }
}

function cpuSeconds(u: NodeJS.CpuUsage): number {
  return (u.user + u.system) / 1e6
}

function merge(results: Array<Extract<ChildMsg, { type: 'end' }>>, parentCpuS: number) {
  let cpu_s = parentCpuS
  let requests = 0
  let errors = 0
  let elapsed_s = 0
  const hist = new Map<number, number>()
  for (const r of results) {
    requests += r.requests
    errors += r.errors
    elapsed_s = Math.max(elapsed_s, r.elapsed_s)
    cpu_s += r.cpu_s
    for (const [key, count] of Object.entries(r.hist)) {
      const k = Number(key)
      hist.set(k, (hist.get(k) ?? 0) + count)
    }
  }
  return { requests, errors, elapsed_s: Number(elapsed_s.toFixed(3)), hist: Object.fromEntries(hist), cpu_s: Number(cpu_s.toFixed(3)) }
}

// Even split; the first total % n parts get one extra.
function share(total: number, n: number, i: number): number {
  return Math.floor(total / n) + (i < total % n ? 1 : 0)
}

function runChild(): void {
  const send = (msg: ChildMsg, done?: () => void) => process.send!(msg, () => done?.())
  const request = JSON.parse(readFileSync(requestFixture, 'utf8')) as TimelineRequest
  const payload: GetTimelineRequest = { req: request }

  const agent = new Agent({ connections: conns })
  const fetchViaAgent = ((input: Parameters<typeof undiciFetch>[0], init?: Parameters<typeof undiciFetch>[1]) => undiciFetch(input, { ...init, dispatcher: agent })) as unknown as Fetch
  const client = new Timeline(values.url!, fetchViaAgent)

  let winStart = Infinity
  let winEnd = Infinity
  let cpu0: NodeJS.CpuUsage
  let running = true
  let requests = 0
  let errors = 0
  const hist = new Map<number, number>()

  const worker = async () => {
    while (running) {
      const t0 = performance.now()
      let ok = true
      try {
        await client.getTimeline(payload)
      } catch {
        ok = false
      }
      const t1 = performance.now()
      if (t1 < winStart || t1 >= winEnd) continue
      requests++
      if (!ok) {
        errors++
        continue
      }
      const key = bucket(Math.round((t1 - t0) * 1000))
      hist.set(key, (hist.get(key) ?? 0) + 1)
    }
  }

  process.on('message', (msg: { type: string }) => {
    if (msg.type !== 'go') return
    for (let i = 0; i < workers; i++) void worker()
    setTimeout(() => {
      cpu0 = process.cpuUsage()
      winStart = performance.now()
      send({ type: 'start' })
    }, warmupMs)
    setTimeout(() => {
      winEnd = performance.now()
      const cpu_s = cpuSeconds(process.cpuUsage(cpu0))
      running = false
      // In-flight calls that complete after this point are dropped by the window check.
      send({
        type: 'end',
        requests,
        errors,
        elapsed_s: (winEnd - winStart) / 1000,
        hist: Object.fromEntries(hist),
        cpu_s,
      }, () => process.exit(0))
    }, warmupMs + durationMs)
  })

  send({ type: 'ready' })
}

// Keys match the Go driver: v < 100 stays as is; otherwise floor to 2 significant digits.
function bucket(us: number): number {
  if (us < 100) return us
  const scale = 10 ** (String(us).length - 2)
  return Math.floor(us / scale) * scale
}
