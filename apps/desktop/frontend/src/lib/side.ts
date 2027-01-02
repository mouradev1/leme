/**
 * Two clusters side by side. `pair` is [left, right] or null (one cluster).
 * The focused column's cluster is the app's active one, so the sidebar, dock
 * and status bar follow it; `follow` keeps the pair in step when the active
 * cluster changes (a click on a column, the cluster list, a Rancher login).
 * Saved in browser storage, best effort.
 */
import { reactive, watch } from 'vue'

export type Pair = [string, string]
export interface Side { pair: Pair | null; focus: 0 | 1; ratio: number }

const KEY = 'leme:side'

export function clean(v: unknown): Side {
  const s = (v ?? {}) as Partial<Side>
  const p = s.pair
  const ok = Array.isArray(p) && p.length === 2 && p.every((c) => typeof c === 'string' && c) && p[0] !== p[1]
  const ratio = Number(s.ratio)
  return { pair: ok ? [p[0], p[1]] : null, focus: s.focus === 1 ? 1 : 0, ratio: ratio >= 0.3 && ratio <= 0.7 ? ratio : 0.5 }
}

function load(): Side {
  try { return clean(JSON.parse(localStorage.getItem(KEY) ?? 'null')) } catch { return clean(null) }
}

export const side = reactive<Side>(load())

watch(side, (s) => {
  try { localStorage.setItem(KEY, JSON.stringify(s)) } catch { /* not restored next time */ }
}, { deep: true })

/** Put `right` beside `left`, focused. No-op when they are the same cluster. */
export function pin(left: string, right: string) {
  if (!left || !right || left === right) return
  side.pair = [left, right]
  side.focus = 1
}

/** `active` is now the app's cluster: focus its column, or put it in the focused one. */
export function follow(active: string) {
  const p = side.pair
  if (!p || !active) return
  const at = p.indexOf(active)
  if (at >= 0) side.focus = at as 0 | 1
  else p[side.focus] = active
}

/** Leave side by side; returns the cluster that stays after removing `gone`. */
export function unpin(gone?: string): string {
  const p = side.pair
  if (!p) return ''
  const stay = gone === p[0] ? p[1] : gone === p[1] ? p[0] : p[side.focus]
  side.pair = null
  side.focus = 0
  return stay
}
