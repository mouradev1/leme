import { test } from 'node:test'
import assert from 'node:assert/strict'
import { peak, summarize } from '@/lib/sizing'

const Mi = 1024 * 1024
const pod = (name: string, workload: string, cpuRequest: number, memRequest: number, memLimit = 0) =>
  ({ namespace: 'a', name, kind: 'Deployment', workload, cpuRequest, memRequest: memRequest * Mi, memLimit: memLimit * Mi })
const used = (cpu: number, memory: number) => ({ cpu, memory: memory * Mi })

test('workloads are summed and judged, worst first', () => {
  const list = summarize(
    [pod('i1', 'idle', 500, 512), pod('i2', 'idle', 500, 512), pod('o1', 'oom', 100, 100, 128), pod('n1', 'none', 0, 0), pod('u1', 'unmeasured', 100, 100)],
    new Map([['a/i1', used(10, 50)], ['a/i2', used(20, 60)], ['a/o1', used(50, 120)], ['a/n1', used(5, 10)]]),
  )
  assert.deepEqual(list.map((w) => [w.name, w.verdict]), [['oom', 'oom'], ['none', 'norequest'], ['idle', 'idle'], ['unmeasured', 'unknown']])
  assert.deepEqual([list[2].pods, list[2].cpuRequest, list[2].cpuUsed], [2, 1000, 30])
})

test('peak keeps the highest sample', () => {
  const m = peak(new Map([['a/x', used(10, 50)]]), new Map([['a/x', used(5, 80)]]))
  assert.deepEqual(m.get('a/x'), used(10, 80))
})
