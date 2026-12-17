import { test } from 'node:test'
import assert from 'node:assert/strict'
import { hostsOf, hostURL } from '@/lib/ingress'

test('hostURL builds http or https links for plain hosts', () => {
  assert.equal(hostURL('shop.example.com'), 'http://shop.example.com/')
  assert.equal(hostURL('shop.example.com', '/api/v1', true), 'https://shop.example.com/api/v1')
  assert.equal(hostURL('intranet.local:8080', '/a b'), 'http://intranet.local:8080/a%20b')
})

test('hostURL refuses wildcards and anything that is not a host name', () => {
  assert.equal(hostURL('*.example.com'), '')
  assert.equal(hostURL(''), '')
  assert.equal(hostURL('javascript:alert(1)'), '')
  assert.equal(hostURL('user@evil.com'), '')
  assert.equal(hostURL('evil.com/path'), '')
  assert.equal(hostURL('-bad.com'), '')
})

test('hostURL drops regex paths', () => {
  assert.equal(hostURL('a.com', '/api(/|$)(.*)'), 'http://a.com/')
  assert.equal(hostURL('a.com', 'relative'), 'http://a.com/')
})

test('hostsOf splits, trims and dedupes the Hosts cell', () => {
  assert.deepEqual(hostsOf('a.mateus,a.mateus, b.com'), ['a.mateus', 'b.com'])
  assert.deepEqual(hostsOf('*'), [])
  assert.deepEqual(hostsOf(''), [])
})
