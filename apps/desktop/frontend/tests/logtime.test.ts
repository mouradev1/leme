import { test } from 'node:test'
import assert from 'node:assert/strict'
import { tsKey } from '@/lib/logtime'

test('tsKey sorts timestamps with different fraction lengths as times', () => {
  const ts = ['2026-12-14T23:10:46.12Z', '2026-12-14T23:10:46.1Z', '2026-12-14T23:10:46Z', '2026-12-14T23:10:45.999999999Z']
  const sorted = [...ts].sort((a, b) => tsKey(a).localeCompare(tsKey(b)))
  assert.deepEqual(sorted, ['2026-12-14T23:10:45.999999999Z', '2026-12-14T23:10:46Z', '2026-12-14T23:10:46.1Z', '2026-12-14T23:10:46.12Z'])
})

test('tsKey keeps odd input as is', () => {
  assert.equal(tsKey(''), '')
  assert.equal(tsKey('short'), 'short')
})
