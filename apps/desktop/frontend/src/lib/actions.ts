import type { resources } from '../../wailsjs/go/models'
import type { Row, RowAction } from './types'

export const actionLabel: Record<RowAction, string> = {
  details: 'Detalhes',
  edit: 'Editar YAML',
  copy: 'Copiar nome',
  logs: 'Logs',
  shell: 'Shell',
  nodeshell: 'Shell no node',
  portforward: 'Port-forward…',
  scale: 'Escalar…',
  restart: 'Reiniciar (rollout)',
  restartpod: 'Reiniciar pod',
  kubectl: 'Copiar comando kubectl…',
  cordon: 'Cordon',
  uncordon: 'Uncordon',
  drain: 'Drain…',
  delete: 'Excluir',
}

export const dangerous = new Set<RowAction>(['delete', 'drain'])

/** Header icon (see icons.ts) for each quick action in the details panel. */
export const actionIcon: Partial<Record<RowAction, string>> = {
  logs: 'logs', shell: 'terminal', nodeshell: 'terminal', portforward: 'forward',
  scale: 'scale', restart: 'refresh', restartpod: 'refresh', kubectl: 'code', cordon: 'ban', uncordon: 'play', drain: 'drain',
}

export const isKind = (k: resources.Ref, group: string, resource: string) =>
  k.group === group && k.resource === resource

// Whether a workload row has pods to show logs for, from the server table's
// cells (fixed layout for built-in kinds). Unknown layout: assume it has.
function hasPods(k: resources.Kind, row: Row): boolean {
  const num = (v: unknown) => (/^\d+$/.test(String(v)) ? Number(v) : NaN)
  if (isKind(k, 'apps', 'replicasets') || isKind(k, 'apps', 'daemonsets')) {
    const current = num(row.cells[2]) // Name, Desired, Current, Ready...
    return Number.isNaN(current) || current > 0
  }
  if (isKind(k, 'apps', 'deployments') || isKind(k, 'apps', 'statefulsets')) {
    const m = /^\d+\/(\d+)$/.exec(String(row.cells[1])) // Ready "1/3": desired after the slash
    return !m || Number(m[1]) > 0
  }
  return true // Jobs keep their finished pods' logs
}

/** Kind-specific quick actions (the generic ones are always appended). */
export function actionsFor(k: resources.Kind, row: Row): RowAction[] {
  const specific: RowAction[] = []
  if (isKind(k, '', 'pods')) specific.push('logs', 'shell', 'restartpod', 'portforward')
  if (isKind(k, '', 'services')) specific.push('portforward')
  if (isKind(k, 'apps', 'deployments') || isKind(k, 'apps', 'statefulsets')) specific.push(...(hasPods(k, row) ? ['logs' as const] : []), 'scale', 'restart')
  if (isKind(k, 'apps', 'daemonsets')) specific.push(...(hasPods(k, row) ? ['logs' as const] : []), 'restart')
  if ((isKind(k, 'apps', 'replicasets') || isKind(k, 'batch', 'jobs')) && hasPods(k, row)) specific.push('logs')
  if (isKind(k, '', 'nodes')) {
    const cordoned = row.cells.some((c) => String(c).includes('SchedulingDisabled'))
    specific.push('nodeshell', cordoned ? 'uncordon' : 'cordon', 'drain')
  }
  const generic: RowAction[] = ['edit', 'copy', 'kubectl']
  if (k.verbs.includes('delete') && !isKind(k, '', 'nodes')) generic.push('delete')
  return [...specific, ...generic]
}
