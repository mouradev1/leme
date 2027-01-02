import { test } from 'node:test'
import assert from 'node:assert/strict'
import { clean, follow, pin, side, unpin } from '@/lib/side'

test('saved state is validated', () => {
  assert.equal(clean({ pair: ['a', 'a'] }).pair, null)
  assert.equal(clean({ pair: ['a'] }).pair, null)
  assert.equal(clean({ pair: ['a', 'b'], ratio: 0.99 }).ratio, 0.5)
})

test('pin, follow and unpin', () => {
  pin('a', 'a')
  assert.equal(side.pair, null)
  pin('a', 'b')
  assert.deepEqual([side.pair, side.focus], [['a', 'b'], 1])
  follow('a') // already shown: only the focus moves
  assert.deepEqual([side.pair, side.focus], [['a', 'b'], 0])
  follow('c') // new cluster goes into the focused column
  assert.deepEqual(side.pair, ['c', 'b'])
  assert.equal(unpin('c'), 'b')
  assert.equal(side.pair, null)
})
