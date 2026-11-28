/** Display order of well-known kinds (sidebar tree and the kind tabs above lists). */
import type { resources } from '../../wailsjs/go/models'

export const KIND_ORDER = [
  'Pod', 'Deployment', 'DaemonSet', 'StatefulSet', 'ReplicaSet', 'Job', 'CronJob',
  'ConfigMap', 'Secret', 'ResourceQuota', 'LimitRange', 'HorizontalPodAutoscaler', 'PodDisruptionBudget',
  'Service', 'Endpoints', 'EndpointSlice', 'Ingress', 'IngressClass', 'NetworkPolicy',
  'PersistentVolumeClaim', 'PersistentVolume', 'StorageClass',
  'ServiceAccount', 'ClusterRole', 'Role', 'ClusterRoleBinding', 'RoleBinding',
]
export const kindRank = (k: resources.Kind) => (KIND_ORDER.indexOf(k.kind) + 1 || 999)
export const sortKinds = (ks: resources.Kind[]) => [...ks].sort((a, b) => kindRank(a) - kindRank(b) || a.kind.localeCompare(b.kind))

/** "Deployment" -> "Deployments", "Ingress" -> "Ingresses", "NetworkPolicy" -> "NetworkPolicies". */
export function pluralKind(kind: string): string {
  if (kind.endsWith('s') && !kind.endsWith('ss')) return kind // Endpoints
  if (/(ss|x|ch|sh)$/.test(kind)) return `${kind}es`
  if (/[^aeiou]y$/.test(kind)) return `${kind.slice(0, -1)}ies`
  return `${kind}s`
}
