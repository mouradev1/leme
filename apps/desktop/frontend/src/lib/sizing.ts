/**
 * Reserved (requests) against used, per workload. Usage is the highest sample
 * seen while the screen is open: metrics-server only tells "now".
 */
export interface PodSize { namespace: string; name: string; kind: string; workload: string; cpuRequest: number; memRequest: number; memLimit: number }
export interface Used { cpu: number; memory: number }
export type Verdict = 'oom' | 'over' | 'norequest' | 'idle' | 'ok' | 'unknown'

export interface Workload {
  key: string
  namespace: string
  kind: string
  name: string
  pods: number
  cpuRequest: number
  cpuUsed: number
  memRequest: number
  memUsed: number
  nearLimit: number // highest memory use of one pod against its limit, 0..1
  verdict: Verdict
}

const Mi = 1024 * 1024
const NEAR_LIMIT = 0.85
const IDLE = 0.3
// Smaller reservations are not worth anyone's time.
const WORTH_CPU = 100
const WORTH_MEM = 128 * Mi

export function verdict(w: Omit<Workload, 'verdict'>, measured: boolean): Verdict {
  if (!measured) return 'unknown'
  if (w.nearLimit >= NEAR_LIMIT) return 'oom'
  if (!w.cpuRequest || !w.memRequest) return 'norequest'
  if (w.memUsed > w.memRequest) return 'over'
  const idleCpu = w.cpuRequest >= WORTH_CPU && w.cpuUsed < w.cpuRequest * IDLE
  const idleMem = w.memRequest >= WORTH_MEM && w.memUsed < w.memRequest * IDLE
  return idleCpu || idleMem ? 'idle' : 'ok'
}

const ORDER: Verdict[] = ['oom', 'over', 'norequest', 'idle', 'ok', 'unknown']

export function summarize(pods: PodSize[], usage: Map<string, Used>): Workload[] {
  const byKey = new Map<string, Omit<Workload, 'verdict'> & { measured: number }>()
  for (const p of pods) {
    const key = `${p.namespace}/${p.kind}/${p.workload}`
    let w = byKey.get(key)
    if (!w) {
      w = { key, namespace: p.namespace, kind: p.kind, name: p.workload, pods: 0, cpuRequest: 0, cpuUsed: 0, memRequest: 0, memUsed: 0, nearLimit: 0, measured: 0 }
      byKey.set(key, w)
    }
    const u = usage.get(`${p.namespace}/${p.name}`)
    w.pods++
    // Compare like with like: a pod without a sample is left out of both sides.
    if (!u) continue
    w.measured++
    w.cpuRequest += p.cpuRequest
    w.memRequest += p.memRequest
    w.cpuUsed += u.cpu
    w.memUsed += u.memory
    if (p.memLimit) w.nearLimit = Math.max(w.nearLimit, u.memory / p.memLimit)
  }
  return [...byKey.values()]
    .map(({ measured, ...w }) => ({ ...w, verdict: verdict(w, measured > 0) }))
    .sort((a, b) => ORDER.indexOf(a.verdict) - ORDER.indexOf(b.verdict) || b.memRequest - b.memUsed - (a.memRequest - a.memUsed))
}

/** Keeps the highest value of each pod across samples. */
export function peak(into: Map<string, Used>, sample: Map<string, Used>): Map<string, Used> {
  const out = new Map(into)
  for (const [k, u] of sample) {
    const old = out.get(k)
    out.set(k, { cpu: Math.max(u.cpu, old?.cpu ?? 0), memory: Math.max(u.memory, old?.memory ?? 0) })
  }
  return out
}
