<script setup lang="ts">
/** Cluster overview: nodes, pod phases, live usage and recent warnings. */
import { tr } from '@/lib/i18n'
import { computed, ref, toRef, watch } from 'vue'
import type { resources } from '../../wailsjs/go/models'
import { useResourceWatch } from '@/composables/useResourceWatch'
import { useMetrics } from '@/composables/useMetrics'
import { useClusters } from '@/stores/clusters'
import type { NavigateTarget } from '@/lib/types'
import { bytes, cell, cpu } from '@/lib/format'
import { deploymentHealth, findProblems } from '@/lib/problems'
import { clusterLabel } from '@/lib/guard'
import { NodeCapacity } from '../../wailsjs/go/api/ResourceAPI'

const props = defineProps<{ cluster: string }>()
const emit = defineEmits<{ navigate: [NavigateTarget] }>()
const store = useClusters()
const server = computed(() => store.sessions[props.cluster]?.server)
const selectedNamespaces = computed(() => store.sessions[props.cluster]?.selectedNamespaces ?? [])

const cl = toRef(props, 'cluster')
const ns = computed(() => (selectedNamespaces.value.length === 1 ? selectedNamespaces.value[0] : ''))
const noQuery = ref<resources.Query>({ namespace: '', labelSelector: '', fieldSelector: '' })

const nodes = useResourceWatch(cl, ref({ group: '', version: 'v1', resource: 'nodes', namespaced: false }), noQuery)
const pods = useResourceWatch(cl, ref({ group: '', version: 'v1', resource: 'pods', namespaced: true }),
  computed(() => ({ namespace: ns.value, labelSelector: '', fieldSelector: '' })))
const warnings = useResourceWatch(cl, ref({ group: '', version: 'v1', resource: 'events', namespaced: true }),
  computed(() => ({ namespace: ns.value, labelSelector: '', fieldSelector: 'type=Warning' })))
const { usage, available } = useMetrics(cl, ref('nodes'), ref(''))

const colIdx = (cols: { name: string }[], name: string) => cols.findIndex((c) => c.name.toLowerCase() === name)

const deployments = useResourceWatch(cl, ref({ group: 'apps', version: 'v1', resource: 'deployments', namespaced: true }),
  computed(() => ({ namespace: ns.value, labelSelector: '', fieldSelector: '' })))
const apps = computed(() => deploymentHealth(deployments.columns.value, deployments.rows.value))

const nodeReady = computed(() => {
  const i = colIdx(nodes.columns.value, 'status')
  return nodes.rows.value.filter((r) => /^Ready/.test(cell(r.cells[i]))).length
})
const podsRunning = computed(() => {
  const i = colIdx(pods.columns.value, 'status')
  return pods.rows.value.filter((r) => /^(Running|Completed|Succeeded)$/.test(cell(r.cells[i]))).length
})

// Allocatable CPU/memory per node; without it (no permission) usage shows alone.
const capacity = ref(new Map<string, { cpu: number; memory: number }>())
watch([cl, () => nodes.rows.value.length], async ([c]) => {
  const list = await NodeCapacity(c).catch(() => null)
  if (list && c === props.cluster) capacity.value = new Map(list.map((n) => [n.name, n]))
}, { immediate: true })

const pct = (used: number, total: number) => (total ? Math.round((used / total) * 100) : null)
const barTone = (p: number | null) => (p === null || p < 80 ? 'bg-sky-500' : p < 90 ? 'bg-amber-400' : 'bg-rose-500')
const numTone = (p: number | null) => (p === null || p < 80 ? 'text-zinc-100' : p < 90 ? 'text-amber-300' : 'text-rose-300')

const totals = computed(() => {
  let c = 0, mem = 0, capC = 0, capM = 0
  for (const u of usage.value.values()) { c += u.cpu; mem += u.memory }
  for (const n of capacity.value.values()) { capC += n.cpu; capM += n.memory }
  return { cpu: c, mem, capCpu: capC, capMem: capM }
})
const meters = computed(() => {
  const t = totals.value
  return [
    { label: tr('CPU'), used: cpu(t.cpu), total: t.capCpu ? tr('{a} de {b} núcleos', { a: cpu(t.cpu), b: Math.round(t.capCpu / 100) / 10 }) : tr('soma dos nodes'), p: pct(t.cpu, t.capCpu) },
    { label: tr('Memória'), used: bytes(t.mem), total: t.capMem ? tr('{a} de {b}', { a: bytes(t.mem), b: bytes(t.capMem) }) : tr('soma dos nodes'), p: pct(t.mem, t.capMem) },
  ]
})
const nodeUsage = computed(() =>
  nodes.rows.value.map((r) => {
    const u = usage.value.get(`/${r.name}`), cap = capacity.value.get(r.name)
    return {
      name: r.name,
      bars: [
        { text: u ? cpu(u.cpu) : '—', p: u && cap ? pct(u.cpu, cap.cpu) : null },
        { text: u ? bytes(u.memory) : '—', p: u && cap ? pct(u.memory, cap.memory) : null },
      ],
    }
  }).sort((a, b) => Math.max(...b.bars.map((x) => x.p ?? 0)) - Math.max(...a.bars.map((x) => x.p ?? 0))))

// Pods that need attention, worst first (from the same live pods watch).
const problems = computed(() => findProblems(pods.columns.value, pods.rows.value))
const problemGroups = computed(() => {
  const m = new Map<string, number>()
  for (const p of problems.value) m.set(p.reason, (m.get(p.reason) ?? 0) + 1)
  return [...m].sort((a, b) => b[1] - a[1])
})
const problemFilter = ref('')
const shownProblems = computed(() => problems.value.filter((p) => !problemFilter.value || p.reason === problemFilter.value).slice(0, 100))

const attention = computed(() => problems.value.length + apps.value.incomplete.length)

const recentWarnings = computed(() => {
  const cols = warnings.columns.value
  const [iReason, iObj, iMsg, iSeen] = ['reason', 'object', 'message', 'last seen'].map((n) => colIdx(cols, n))
  return [...warnings.rows.value]
    .sort((a, b) => (b.created ? Date.parse(b.created) : 0) - (a.created ? Date.parse(a.created) : 0))
    .slice(0, 50)
    .map((r) => ({ uid: r.uid, ns: r.namespace, reason: cell(r.cells[iReason]), obj: cell(r.cells[iObj]), msg: cell(r.cells[iMsg]), seen: cell(r.cells[iSeen]) }))
})
</script>

<template>
  <div class="h-full overflow-auto px-6 py-5">
    <div class="mb-4 flex min-w-0 flex-wrap items-baseline gap-x-3 gap-y-1">
      <h1 class="min-w-0 truncate text-lg font-semibold text-zinc-100" :title="cluster">{{ clusterLabel(cluster) }}</h1>
      <span class="min-w-0 truncate text-xs text-zinc-500" :title="server?.server">{{ server?.version }} · {{ server?.server }}</span>
      <span v-if="ns" class="rounded bg-sky-500/15 px-1.5 py-0.5 text-xs text-sky-300">namespace {{ ns }}</span>
    </div>

    <div class="flex flex-wrap gap-px overflow-hidden rounded-lg border border-zinc-800 bg-zinc-800">
      <button class="readout hover:bg-zinc-900" @click="emit('navigate', { kind: 'Node' })">
        <div class="card-label">{{ tr('Nodes prontos') }}</div>
        <div class="card-value" :class="!nodes.loading.value && nodeReady < nodes.rows.value.length && '!text-rose-300'">
          {{ nodes.loading.value ? '—' : nodeReady }}<span class="of">/ {{ nodes.rows.value.length }}</span>
        </div>
      </button>
      <button class="readout hover:bg-zinc-900" @click="emit('navigate', { kind: 'Pod' })">
        <div class="card-label">{{ tr('Pods rodando') }}</div>
        <div class="card-value">{{ pods.loading.value ? '—' : podsRunning }}<span class="of">/ {{ pods.rows.value.length }}</span></div>
      </button>
      <button class="readout hover:bg-zinc-900" @click="emit('navigate', { kind: 'Deployment' })">
        <div class="card-label">{{ tr('Deployments completos') }}</div>
        <div class="card-value">{{ deployments.loading.value ? '—' : apps.complete }}<span class="of">/ {{ apps.complete + apps.incomplete.length }}</span></div>
        <div v-if="apps.stopped" class="sub">{{ tr('{n} com 0 réplicas', { n: apps.stopped }) }}</div>
      </button>
      <div v-for="m in meters" :key="m.label" class="readout">
        <div class="card-label">{{ m.label }}</div>
        <template v-if="available">
          <div class="card-value" :class="numTone(m.p)">{{ m.p === null ? m.used : `${m.p}%` }}</div>
          <div v-if="m.p !== null" class="meter my-1"><div :class="barTone(m.p)" :style="{ width: `${Math.min(m.p, 100)}%` }" /></div>
          <div class="sub">{{ m.total }}</div>
        </template>
        <template v-else>
          <div class="card-value">—</div>
          <div class="sub">{{ tr('metrics-server ausente') }}</div>
        </template>
      </div>
    </div>

    <!-- Attention: one quiet line when all is well -->
    <p v-if="!attention && !pods.loading.value" class="mt-4 flex items-center gap-2 text-xs text-zinc-300">
      <span class="h-2 w-2 rounded-full bg-emerald-500" />
      {{ ns ? tr('nenhum pod com problema em {ns}', { ns }) : tr('nenhum pod com problema') }}
    </p>
    <section v-else-if="attention" class="card mt-4 !border-rose-900/60">
      <h2 class="card-label mb-2 flex flex-wrap items-center gap-2">
        {{ tr('Precisa de atenção') }}
        <span class="rounded-full bg-rose-500/15 px-1.5 text-rose-300">{{ attention }}</span>
        <span class="ml-auto flex flex-wrap gap-1 font-normal">
          <button
            v-for="[r, n] in problemGroups" :key="r"
            class="rounded px-1.5 py-0.5 text-[0.6875rem]" :class="problemFilter === r ? 'bg-zinc-700 text-zinc-100' : 'bg-zinc-800/80 text-zinc-400 hover:text-zinc-100'"
            @click="problemFilter = problemFilter === r ? '' : r"
          >{{ r }} {{ n }}</button>
        </span>
      </h2>
      <ul class="max-h-80 divide-y divide-zinc-800/80 overflow-auto">
        <template v-if="!problemFilter">
          <li v-for="d in apps.incomplete" :key="d.uid">
            <button class="attn" @click="emit('navigate', { kind: 'Deployment', search: d.name, namespace: d.namespace, open: true })">
              <span class="h-2 w-2 shrink-0 rounded-full" :class="d.ready ? 'bg-amber-400' : 'bg-rose-500'" />
              <span class="w-36 shrink-0 truncate font-medium" :class="d.ready ? 'text-amber-300' : 'text-rose-300'">Deployment</span>
              <span class="min-w-0 flex-1 truncate text-zinc-200">{{ d.name }}</span>
              <span class="min-w-0 truncate text-zinc-500">{{ tr('{a} de {b} réplicas prontas', { a: d.ready, b: d.desired }) }}</span>
              <span class="w-28 shrink-0 truncate text-right text-zinc-500">{{ d.namespace }}</span>
            </button>
          </li>
        </template>
        <li v-for="p in shownProblems" :key="p.uid">
          <button class="attn" :title="tr('Abrir o pod (o painel mostra a causa e o que fazer)')" @click="emit('navigate', { kind: 'Pod', search: p.name, namespace: p.namespace, open: true })">
            <span class="h-2 w-2 shrink-0 rounded-full" :class="p.severity === 'critical' ? 'bg-rose-500' : 'bg-amber-400'" />
            <span class="w-36 shrink-0 truncate font-medium" :class="p.severity === 'critical' ? 'text-rose-300' : 'text-amber-300'">{{ p.reason }}</span>
            <span class="min-w-0 flex-1 truncate text-zinc-200">{{ p.name }}</span>
            <span class="min-w-0 truncate text-zinc-500">
              <template v-if="p.restarts">{{ tr('{n} reinícios', { n: p.restarts }) }}<template v-if="p.last">, {{ tr('último há {a}', { a: p.last }) }}</template></template>
              <template v-else>{{ p.hint }}</template>
            </span>
            <span class="w-28 shrink-0 truncate text-right text-zinc-500">{{ p.namespace }}</span>
          </button>
        </li>
      </ul>
    </section>

    <section v-if="available && nodeUsage.length" class="card mt-4">
      <div class="node-row card-label mb-1"><span>{{ tr('Uso por node') }}</span><span>CPU</span><span>{{ tr('Memória') }}</span></div>
      <ul class="max-h-80 overflow-auto">
        <li v-for="n in nodeUsage" :key="n.name" class="node-row py-1 text-xs">
          <button class="truncate text-left text-zinc-300 hover:text-sky-300" :title="n.name" @click="emit('navigate', { kind: 'Node', search: n.name })">{{ n.name }}</button>
          <span v-for="(b, i) in n.bars" :key="i" class="flex items-center gap-2" :title="b.text">
            <span class="meter flex-1"><div :class="barTone(b.p)" :style="{ width: `${Math.min(b.p ?? 0, 100)}%` }" /></span>
            <span class="w-14 shrink-0 text-right tabular-nums" :class="b.p !== null && b.p >= 80 ? numTone(b.p) : 'text-zinc-400'">{{ b.p === null ? b.text : `${b.p}%` }}</span>
          </span>
        </li>
      </ul>
    </section>

    <section class="mt-4 min-w-0">
      <h2 class="card-label mb-2 flex items-center gap-2">
        {{ tr('Warnings recentes') }}
        <span v-if="recentWarnings.length" class="rounded-full bg-amber-500/15 px-1.5 text-amber-300">{{ warnings.rows.value.length }}</span>
        <span v-else class="font-normal">{{ tr('Nenhum warning no momento.') }}</span>
      </h2>
      <ul v-if="recentWarnings.length" class="max-h-[420px] divide-y divide-zinc-800/80 overflow-auto rounded-lg border border-zinc-800">
        <li v-for="w in recentWarnings" :key="w.uid" class="px-3 py-2 text-xs">
          <div class="flex gap-2">
            <span class="font-medium text-amber-300">{{ w.reason }}</span>
            <span class="truncate text-zinc-400">{{ w.ns }}/{{ w.obj }}</span>
            <span class="ml-auto shrink-0 text-zinc-600">{{ w.seen }}</span>
          </div>
          <p class="mt-0.5 break-words text-zinc-400">{{ w.msg }}</p>
        </li>
      </ul>
    </section>
  </div>
</template>

<style scoped>
@reference "../style.css";
.card { @apply rounded-lg border border-zinc-800 p-4; }
.readout { @apply flex-1 basis-44 bg-zinc-950 px-4 py-3 text-left; }
.card-label { @apply text-xs font-semibold text-zinc-500; }
.card-value { @apply mt-1 text-2xl font-semibold text-zinc-100 tabular-nums; }
.of { @apply ml-1 text-base font-normal text-zinc-500; }
.sub { @apply truncate text-[0.6875rem] text-zinc-500; }
.meter { @apply block h-1.5 overflow-hidden rounded-full bg-zinc-800; }
.meter > div { @apply h-full rounded-full; }
.node-row { display: grid; grid-template-columns: minmax(0, 1.2fr) minmax(0, 1fr) minmax(0, 1fr); align-items: center; column-gap: 1.25rem; }
.attn { @apply flex w-full items-center gap-3 px-1 py-1.5 text-left text-xs hover:bg-zinc-800/50; }
</style>
