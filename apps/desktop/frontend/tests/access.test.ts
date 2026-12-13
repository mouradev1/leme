import assert from 'node:assert/strict'
import { test } from 'node:test'
import { checksFor } from '../src/lib/access'
import { kind } from './helpers'

const deploy = kind('Deployment', 'apps', 'deployments')

test('each action asks for the permission kubectl would need', () => {
  assert.deepEqual(checksFor('scale', deploy, 'web'), [{ verb: 'patch', group: 'apps', resource: 'deployments', subresource: 'scale', namespace: 'web' }])
  assert.deepEqual(checksFor('shell', deploy, 'web'), [{ verb: 'create', group: '', resource: 'pods', subresource: 'exec', namespace: 'web' }])
  assert.deepEqual(checksFor('runnow', kind('CronJob', 'batch', 'cronjobs'), 'jobs'), [{ verb: 'create', group: 'batch', resource: 'jobs', subresource: '', namespace: 'jobs' }])
  assert.equal(checksFor('drain', kind('Node', '', 'nodes'), '').length, 2)
  assert.equal(checksFor('nodeshell', kind('Node', '', 'nodes'), '')[0].namespace, 'kube-system')
})

test('read-only conveniences need nothing extra', () => {
  for (const a of ['details', 'copy', 'kubectl'] as const) assert.deepEqual(checksFor(a, deploy, 'web'), [])
})
