import assert from 'node:assert/strict'
import { test } from 'node:test'
import { pluralKind, sortKinds } from '../src/lib/kinds'
import { findProblems } from '../src/lib/problems'
import { makeMatcher } from '../src/lib/search'
import { statusTone } from '../src/lib/status'
import { bytes } from '../src/lib/format'
import { kind, row } from './helpers'

test('pluralKind', () => {
  assert.equal(pluralKind('Deployment'), 'Deployments')
  assert.equal(pluralKind('Ingress'), 'Ingresses')
  assert.equal(pluralKind('NetworkPolicy'), 'NetworkPolicies')
  assert.equal(pluralKind('Endpoints'), 'Endpoints')
})

test('sortKinds puts well-known kinds first, then by name', () => {
  const got = sortKinds([kind('Zeta', 'x', 'zetas'), kind('Service', '', 'services'), kind('Pod', '', 'pods'), kind('Alpha', 'x', 'alphas')]).map((k) => k.kind)
  assert.deepEqual(got, ['Pod', 'Service', 'Alpha', 'Zeta'])
})

test('findProblems flags crashes, stuck pods and unready ones', () => {
  const cols = ['Name', 'Ready', 'Status', 'Restarts', 'Age'].map((name) => ({ name }))
  const rows = [
    row('ok', ['1/1', 'Running', '0', '1h']),
    row('crash', ['0/1', 'CrashLoopBackOff', '7', '1h']),
    row('stuck', ['0/1', 'Pending', '0', '10m']),
    row('young', ['0/1', 'Pending', '0', '30s']),
    row('unready', ['1/2', 'Running', '0', '1h']),
    row('done', ['0/1', 'Completed', '0', '1h']),
  ]
  const got = findProblems(cols, rows).map((p) => `${p.name}:${p.severity}`)
  assert.deepEqual(got, ['crash:critical', 'stuck:warning', 'unready:warning'])
})

test('makeMatcher: AND terms, exclusion, regex errors', () => {
  const a = row('nginx-1', ['Running'], { namespace: 'web' })
  const b = row('api-1', ['Running'], { namespace: 'kube-system' })
  const m = makeMatcher('running !kube-system', false, false)!
  assert.deepEqual([a, b].filter(m.test).map((r) => r.name), ['nginx-1'])
  assert.ok(makeMatcher('(', false, true)!.error)
  assert.equal(makeMatcher('  ', false, false), null)
})

test('statusTone and bytes', () => {
  assert.equal(statusTone('CrashLoopBackOff'), 'bad')
  assert.equal(statusTone('Pending'), 'warn')
  assert.equal(statusTone('Running'), 'ok')
  assert.match(bytes(1536 * 1024), /1[.,]5\s?Mi/)
})
