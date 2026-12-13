/**
 * "Copy as kubectl": the commands for an object, ready to paste (see
 * KubectlDialog). Kept apart from the component so it can be tested.
 */
import type { resources } from '../../wailsjs/go/models'
import { isKind } from './actions'
import { tr } from './i18n'
import type { Row } from './types'

/** Shell-quotes a value unless it is made only of safe characters. */
export const q = (s: string) => (/^[\w.@:/=+-]+$/.test(s) ? s : `'${s.replace(/'/g, `'\\''`)}'`)

/**
 * fromRancher: Rancher clusters exist only inside Leme (no kubeconfig entry),
 * so --context would not work outside it; Leme's local terminal is already
 * pointed at them.
 */
export function kubectlCommands(cluster: string, k: resources.Kind, row: Row, fromRancher: boolean): [label: string, command: string][] {
  const ns = row.namespace
  const base = `kubectl${fromRancher ? '' : ` --context ${q(cluster)}`}${ns ? ` -n ${q(ns)}` : ''}`
  const ref = `${k.resource}${k.group ? `.${k.group}` : ''}/${row.name}`
  const out: [string, string][] = [
    [tr('Ver o YAML'), `${base} get ${ref} -o yaml`],
    [tr('Descrever (eventos e estado)'), `${base} describe ${ref}`],
  ]
  if (isKind(k, '', 'pods')) {
    out.push(
      [tr('Logs ao vivo'), `${base} logs -f ${row.name} --all-containers`],
      [tr('Logs da execução anterior'), `${base} logs ${row.name} --previous --all-containers`],
      [tr('Shell no container'), `${base} exec -it ${row.name} -- sh`],
      [tr('Reiniciar (excluir o pod)'), `${base} delete pod ${row.name}`],
    )
  }
  const workload = isKind(k, 'apps', 'deployments') || isKind(k, 'apps', 'statefulsets') || isKind(k, 'apps', 'daemonsets')
  if (workload) {
    out.push(
      [tr('Logs ao vivo'), `${base} logs -f ${ref} --all-containers`],
      [tr('Reiniciar (rollout)'), `${base} rollout restart ${ref}`],
      [tr('Acompanhar o rollout'), `${base} rollout status ${ref}`],
      [tr('Histórico de versões'), `${base} rollout history ${ref}`],
    )
    if (!isKind(k, 'apps', 'daemonsets')) out.push([tr('Escalar'), `${base} scale ${ref} --replicas=2`])
    if (isKind(k, 'apps', 'deployments')) out.push([tr('Voltar para a versão anterior'), `${base} rollout undo ${ref}`])
  }
  if (isKind(k, 'batch', 'cronjobs')) {
    const n = row.name
    out.push(
      [tr('Executar agora'), `${base} create job --from=cronjob/${n} ${q(`${n.slice(0, 44)}-manual`)}`],
      [tr('Suspender agendamento'), `${base} patch cronjob ${n} -p '{"spec":{"suspend":true}}'`],
      [tr('Retomar agendamento'), `${base} patch cronjob ${n} -p '{"spec":{"suspend":false}}'`],
    )
  }
  if (isKind(k, '', 'services')) out.push([tr('Port-forward'), `${base} port-forward ${ref} 8080:80`])
  if (isKind(k, '', 'nodes')) {
    out.push(
      [tr('Cordon'), `${base} cordon ${row.name}`],
      [tr('Drain'), `${base} drain ${row.name} --ignore-daemonsets --delete-emptydir-data`],
    )
  }
  return out
}
