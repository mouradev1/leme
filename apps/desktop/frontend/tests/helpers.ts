// Small builders shared by the tests (types are stripped by Node).
import type { resources } from '../wailsjs/go/models'
import type { Row } from '../src/lib/types'

export function kind(kindName: string, group: string, resource: string, verbs = ['get', 'list', 'delete', 'update', 'patch']): resources.Kind {
  return { kind: kindName, group, version: 'v1', resource, namespaced: true, verbs, category: '' } as unknown as resources.Kind
}

export function row(name: string, cells: unknown[] = [], extra: Partial<Row> = {}): Row {
  return { uid: name, name, namespace: 'ns', created: null, rv: '1', cells: [name, ...cells], ...extra }
}
