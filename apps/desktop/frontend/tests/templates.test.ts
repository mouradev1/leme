import { test } from 'node:test'
import assert from 'node:assert/strict'
import { render, templateFor, TEMPLATES } from '@/lib/templates'

test('templates render with the namespace, cluster-wide ones without', () => {
  assert.equal(new Set(TEMPLATES.map((t) => t.id)).size, TEMPLATES.length)
  assert.match(render(templateFor('apps', 'Deployment')!, 'loja'), /kind: Deployment\nmetadata:\n  name: web\n  namespace: loja\nspec:/)
  assert.doesNotMatch(render(templateFor('', 'Namespace')!, 'loja'), /namespace: loja/)
})
