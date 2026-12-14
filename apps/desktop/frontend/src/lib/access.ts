/**
 * Hide actions the user's RBAC does not allow (like `kubectl auth can-i`).
 *
 * Answers are fetched in batches and cached per cluster for a few minutes.
 * Until an answer arrives, the action is shown: hiding is a convenience, the
 * server still refuses what is forbidden.
 */
import { reactive } from 'vue'
import { CanI } from '../../wailsjs/go/api/ResourceAPI'
import type { resources } from '../../wailsjs/go/models'
import { actionsFor } from './actions'
import { allowedIn } from './guard'
import type { Row, RowAction } from './types'

export interface Check { verb: string; group: string; resource: string; subresource: string; namespace: string }

const c = (verb: string, group: string, resource: string, namespace: string, subresource = ''): Check =>
  ({ verb, group, resource, subresource, namespace })

/** What an action needs. Empty: nothing beyond seeing the object (copy, details...). */
export function checksFor(action: RowAction, k: resources.Ref, ns: string): Check[] {
  const self = (verb: string, sub = '') => c(verb, k.group, k.resource, ns, sub)
  switch (action) {
    case 'edit': return [self('update')]
    case 'delete': case 'restartpod': return [self('delete')]
    case 'scale': return [self('patch', 'scale')]
    case 'restart': case 'suspend': case 'resume': return [self('patch')]
    case 'logs': return [c('get', '', 'pods', ns, 'log')]
    case 'shell': case 'files': return [c('create', '', 'pods', ns, 'exec')]
    case 'portforward': return [c('create', '', 'pods', ns, 'portforward')]
    case 'nodeshell': return [c('create', '', 'pods', 'kube-system')]
    case 'cordon': case 'uncordon': return [c('patch', '', 'nodes', '')]
    case 'drain': return [c('patch', '', 'nodes', ''), c('create', '', 'pods', '', 'eviction')]
    case 'runnow': return [c('create', 'batch', 'jobs', ns)]
    default: return []
  }
}

const keyOf = (ch: Check) => `${ch.verb} ${ch.group}/${ch.resource}/${ch.subresource} ${ch.namespace}`
const TTL = 5 * 60_000

// cluster -> check key -> answer (absent: not asked yet)
const answers = reactive(new Map<string, Map<string, { ok: boolean; at: number }>>())
const pending = new Map<string, Map<string, Check>>()
const inFlight = new Set<string>()
let timer = 0

function ask(cluster: string, ch: Check) {
  const k = keyOf(ch)
  if (inFlight.has(`${cluster}|${k}`)) return
  let p = pending.get(cluster)
  if (!p) pending.set(cluster, (p = new Map()))
  p.set(k, ch)
  timer ||= window.setTimeout(flush, 30)
}

function flush() {
  timer = 0
  for (const [cluster, batch] of pending) {
    pending.delete(cluster)
    const list = [...batch.values()].slice(0, 64)
    const keys = list.map(keyOf)
    keys.forEach((k) => inFlight.add(`${cluster}|${k}`))
    CanI(cluster, list as resources.AccessCheck[])
      .then((res) => {
        let m = answers.get(cluster)
        if (!m) answers.set(cluster, (m = new Map()))
        const at = Date.now()
        keys.forEach((k, i) => m!.set(k, { ok: res[i] !== false, at }))
      })
      .catch(() => { /* unknown: keep showing the actions */ })
      .finally(() => keys.forEach((k) => inFlight.delete(`${cluster}|${k}`)))
  }
}

/** false only when the cluster said no; unknown counts as allowed (and is asked for). */
function allowed(cluster: string, ch: Check): boolean {
  const a = answers.get(cluster)?.get(keyOf(ch))
  if (!a || Date.now() - a.at > TTL) ask(cluster, ch)
  return a ? a.ok : true
}

/**
 * Whether the user may create this kind here. Namespaced kinds are only
 * checked for one namespace: with several (or all) selected, a user allowed in
 * just some of them must still see the button.
 */
export function canCreate(cluster: string, k: resources.Ref & { namespaced: boolean }, ns: string): boolean {
  if (!cluster || (k.namespaced && !ns)) return true
  return allowed(cluster, c('create', k.group, k.resource, k.namespaced ? ns : ''))
}

/** The actions the user may run on this object, by the cluster's RBAC. */
export function permitted(cluster: string, k: resources.Ref, ns: string, actions: RowAction[]): RowAction[] {
  if (!cluster) return actions
  return actions.filter((a) => checksFor(a, k, ns).every((ch) => allowed(cluster, ch)))
}

/** Forget a cluster's answers (after logging in again, a role change...). */
export function forgetAccess(cluster: string) {
  answers.delete(cluster)
}

/** Quick actions for a row: kind-specific ones, minus what read-only mode or RBAC rule out. */
export const rowActions = (cluster: string, k: resources.Kind, row: Row): RowAction[] =>
  permitted(cluster, k, row.namespace ?? '', allowedIn(cluster, actionsFor(k, row)))
