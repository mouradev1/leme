import assert from 'node:assert/strict'
import { test } from 'node:test'
import { kubectlCommands, q } from '../src/lib/kubectl'
import { kind, row } from './helpers'

test('q quotes only what the shell would split or expand', () => {
  assert.equal(q('prod-eu.cluster/a'), 'prod-eu.cluster/a')
  assert.equal(q('my cluster'), `'my cluster'`)
  assert.equal(q(`it's`), `'it'\\''s'`)
})

test('context is passed except for Rancher clusters', () => {
  const pod = kind('Pod', '', 'pods')
  assert.match(kubectlCommands('my ctx', pod, row('p'), false)[0][1], /^kubectl --context 'my ctx' -n ns get pods\/p -o yaml$/)
  assert.match(kubectlCommands('prod/web', pod, row('p'), true)[0][1], /^kubectl -n ns get pods\/p/)
})

test('CronJob commands include run now and suspend', () => {
  const cmds = kubectlCommands('c', kind('CronJob', 'batch', 'cronjobs'), row('backup'), false).map(([, c]) => c)
  assert.ok(cmds.some((c) => c.includes('create job --from=cronjob/backup backup-manual')))
  assert.ok(cmds.some((c) => c.includes(`patch cronjob backup -p '{"spec":{"suspend":true}}'`)))
})
