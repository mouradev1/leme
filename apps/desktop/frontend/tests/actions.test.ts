import assert from 'node:assert/strict'
import { test } from 'node:test'
import { actionsFor, cronSuspended } from '../src/lib/actions'
import { kind, row } from './helpers'

const cron = kind('CronJob', 'batch', 'cronjobs')

test('cronSuspended reads the Suspend cell whatever the table layout', () => {
  // Name, Schedule, Suspend, Active, Last Schedule, Age (older servers)
  assert.equal(cronSuspended(row('a', ['*/5 * * * *', 'True', 0, '2m', '1d'])), true)
  // Name, Schedule, Timezone, Suspend, ... (newer servers)
  assert.equal(cronSuspended(row('a', ['*/5 * * * *', '<none>', 'False', 0, '2m', '1d'])), false)
})

test('CronJobs offer run now and suspend or resume', () => {
  assert.deepEqual(actionsFor(cron, row('a', ['0 3 * * *', 'False'])).slice(0, 2), ['runnow', 'suspend'])
  assert.deepEqual(actionsFor(cron, row('a', ['0 3 * * *', 'True'])).slice(0, 2), ['runnow', 'resume'])
})

test('pods offer copying files; nodes are never deleted from the menu', () => {
  assert.ok(actionsFor(kind('Pod', '', 'pods'), row('p', ['1/1', 'Running'])).includes('files'))
  const node = actionsFor(kind('Node', '', 'nodes'), row('n', ['Ready,SchedulingDisabled']))
  assert.ok(node.includes('uncordon') && !node.includes('cordon') && !node.includes('delete'))
})

test('delete appears only with the delete verb', () => {
  assert.ok(!actionsFor(kind('Pod', '', 'pods', ['get']), row('p')).includes('delete'))
})
