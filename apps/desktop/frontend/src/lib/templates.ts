/**
 * Starting points for new resources. Each one is accepted by the API server as
 * written; the user changes names, images and sizes. No secrets, nothing
 * privileged, images with a version.
 */
import { tr } from '@/lib/i18n'

export interface Template {
  id: string
  group: string
  kind: string
  label: string // shown in the editor's picker, through tr()
  namespaced: boolean
  apiVersion: string
  name: string
  body: string // everything after metadata
}

const indent = (text: string, n: number) => text.split('\n').map((l) => (l ? ' '.repeat(n) + l : l)).join('\n')

const container = (name: string, image: string, port?: number) => `- name: ${name}
  image: ${image}
${port ? `  ports:\n    - containerPort: ${port}\n` : ''}  resources:
    requests:
      cpu: 50m
      memory: 64Mi
    limits:
      memory: 128Mi`

const probes = `  readinessProbe:
    httpGet:
      path: /
      port: 80
  livenessProbe:
    httpGet:
      path: /
      port: 80
    initialDelaySeconds: 10`

/** Deployment, StatefulSet and DaemonSet share selector + pod template. */
const workload = (app: string, containers: string, head = '', tail = '') => `spec:
${head}  selector:
    matchLabels:
      app: ${app}
  template:
    metadata:
      labels:
        app: ${app}
    spec:
      containers:
${indent(containers, 8)}${tail}`

const jobSpec = (command: string) => `backoffLimit: 2
template:
  spec:
    restartPolicy: Never
    containers:
      - name: tarefa
        image: busybox:1.36
        command: ["sh", "-c", "${command}"]`

const t = (id: string, apiVersion: string, kind: string, label: string, name: string, body: string, namespaced = true): Template => ({
  id, apiVersion, kind, label, name, body, namespaced,
  group: apiVersion.includes('/') ? apiVersion.split('/')[0] : '',
})

export const TEMPLATES: Template[] = [
  t('pod', 'v1', 'Pod', 'Pod simples', 'meu-pod', `spec:
  containers:
${indent(container('app', 'nginx:1.27', 80), 4)}`),
  t('pod-debug', 'v1', 'Pod', 'Pod para testes (shell)', 'debug', `spec:
  restartPolicy: Never
  containers:
    - name: shell
      image: busybox:1.36
      command: ["sleep", "3600"]`),
  t('deployment', 'apps/v1', 'Deployment', 'Deployment web', 'web', workload('web', container('web', 'nginx:1.27', 80), '  replicas: 2\n')),
  t('deployment-full', 'apps/v1', 'Deployment', 'Deployment com probes e variáveis', 'api', workload('api', `${container('api', 'nginx:1.27', 80)}
  env:
    - name: AMBIENTE
      value: producao
${probes}`, '  replicas: 2\n  strategy:\n    rollingUpdate:\n      maxSurge: 1\n      maxUnavailable: 0\n')),
  t('statefulset', 'apps/v1', 'StatefulSet', 'StatefulSet com disco', 'banco', workload('banco', `${container('postgres', 'postgres:17', 5432)}
  env:
    - name: POSTGRES_PASSWORD
      valueFrom:
        secretKeyRef:
          name: banco
          key: senha
  volumeMounts:
    - name: dados
      mountPath: /var/lib/postgresql/data
      subPath: pgdata`, '  serviceName: banco\n  replicas: 1\n', `
  volumeClaimTemplates:
    - metadata:
        name: dados
      spec:
        accessModes: ["ReadWriteOnce"]
        resources:
          requests:
            storage: 5Gi`)),
  t('daemonset', 'apps/v1', 'DaemonSet', 'DaemonSet (um pod por node)', 'agente', workload('agente', container('agente', 'busybox:1.36') + '\n  command: ["sleep", "infinity"]')),
  t('job', 'batch/v1', 'Job', 'Job (roda uma vez)', 'tarefa', `spec:
${indent(jobSpec('echo pronto'), 2)}`),
  t('cronjob', 'batch/v1', 'CronJob', 'CronJob (agendado)', 'rotina', `spec:
  schedule: "0 3 * * *" # todo dia às 3h
  concurrencyPolicy: Forbid
  jobTemplate:
    spec:
${indent(jobSpec('date'), 6)}`),
  t('service', 'v1', 'Service', 'Service interno (ClusterIP)', 'web', `spec:
  selector:
    app: web
  ports:
    - name: http
      port: 80
      targetPort: 80`),
  t('service-lb', 'v1', 'Service', 'Service externo (LoadBalancer)', 'web-publico', `spec:
  type: LoadBalancer
  selector:
    app: web
  ports:
    - name: http
      port: 80
      targetPort: 80`),
  t('ingress', 'networking.k8s.io/v1', 'Ingress', 'Ingress com TLS', 'web', `spec:
  ingressClassName: nginx
  tls:
    - hosts: ["app.exemplo.com"]
      secretName: web-tls
  rules:
    - host: app.exemplo.com
      http:
        paths:
          - path: /
            pathType: Prefix
            backend:
              service:
                name: web
                port:
                  number: 80`),
  t('configmap', 'v1', 'ConfigMap', 'ConfigMap', 'config', `data:
  LOG_LEVEL: info
  app.properties: |
    chave=valor`),
  t('secret', 'v1', 'Secret', 'Secret', 'credenciais', `type: Opaque
stringData:
  usuario: admin
  senha: troque-aqui`),
  t('pvc', 'v1', 'PersistentVolumeClaim', 'Disco (PersistentVolumeClaim)', 'dados', `spec:
  accessModes: ["ReadWriteOnce"]
  resources:
    requests:
      storage: 5Gi`),
  t('hpa', 'autoscaling/v2', 'HorizontalPodAutoscaler', 'Autoscaling por CPU (HPA)', 'web', `spec:
  scaleTargetRef:
    apiVersion: apps/v1
    kind: Deployment
    name: web
  minReplicas: 2
  maxReplicas: 5
  metrics:
    - type: Resource
      resource:
        name: cpu
        target:
          type: Utilization
          averageUtilization: 70`),
  t('namespace', 'v1', 'Namespace', 'Namespace', 'meu-namespace', '', false),
]

export const templateFor = (group: string, kind: string) => TEMPLATES.find((x) => x.group === group && x.kind === kind)

export function render(x: Template, namespace: string): string {
  const head = `# ${tr('Ajuste o manifesto e clique em Aplicar (⌘S).')}\n# ${tr('Use "Diff" para validar no servidor antes (dry-run).')}\n`
  const ns = x.namespaced ? `  namespace: ${namespace}\n` : ''
  return `${head}apiVersion: ${x.apiVersion}\nkind: ${x.kind}\nmetadata:\n  name: ${x.name}\n${ns}${x.body ? `${x.body}\n` : ''}`
}
