<script setup lang="ts">
import { useNow } from '@/composables/useNow'
import { rowActions } from '@/lib/access'
import { tr } from '@/lib/i18n'
import { isPinned, togglePin } from '@/lib/recents'
import EnvSection from './EnvSection.vue'
import ServiceEndpoints from './ServiceEndpoints.vue'
import IngressRules from './IngressRules.vue'
import RolloutSection from './RolloutSection.vue'
import PodLogTail from './PodLogTail.vue'
/**
 * Side panel for one object: properties (server table columns, generic for
 * any kind), labels, owner, live metrics, ConfigMap/Secret data editing and
 * the object's events (a scoped live watch on core/v1 events).
 */
import { computed, onBeforeUnmount, ref } from 'vue'
import { ClipboardSetText } from '../../wailsjs/runtime/runtime'
import type { resources } from '../../wailsjs/go/models'
import { useResourceWatch } from '@/composables/useResourceWatch'
import type { Column, NavigateTarget, Row, RowAction, ContainerAction } from '@/lib/types'
import { actionIcon, actionLabel, dangerous, isKind } from '@/lib/actions'
import { age, bytes, cell, cpu } from '@/lib/format'
import { STATUS_COLUMNS, statusTone, toneClass } from '@/lib/status'
import type { Usage } from '@/composables/useMetrics'
import DataSection from './DataSection.vue'
import PodDiagnoses from './PodDiagnoses.vue'
import PodSection from './PodSection.vue'
import RelatedPods from './RelatedPods.vue'
import { usePodDetails } from '@/composables/usePodDetails'
import Icon from './Icon.vue'
import { usePanelWidth } from '@/lib/resize'

const props = defineProps<{
  cluster: string
  kind: resources.Kind
  row: Row
  columns: Column[]
  usage?: Usage
  gone?: boolean // object was deleted while the panel was open
  back?: string // opened from another object (e.g. a pod's node): label to go back to it
  peek?: boolean // opened from a link, not from this kind's own list
}>()
const emit = defineEmits<{
  close: []
  back: []
  open: [] // show this object's kind in the main list
  action: [RowAction, Row]
  navigate: [NavigateTarget]
  container: [action: ContainerAction, container: string, row: Row]
}>()

const now = useNow(() => created.value)

const extraProps = computed(() =>
  props.columns
    .map((c, i) => ({ name: c.name, value: cell(props.row.cells[i]) }))
    .filter((p, i) => i > 0 && p.name !== 'Age' && p.value !== '' && p.value !== '<none>'),
)
const labels = computed(() => Object.entries(props.row.labels ?? {}))
const labelsOpen = ref(false)
const created = computed(() => (props.row.created ? Date.parse(props.row.created) : 0))

// Pods get a richer, structured view (containers, metrics, restart diagnosis).
// The drawer is keyed by uid, so the kind is fixed for its lifetime.
const isPod = isKind(props.kind, '', 'pods')
// Kinds with a pod template: their environment is shown from the template.
const hasTemplate = ['deployments', 'statefulsets', 'daemonsets', 'replicasets'].some((r) => isKind(props.kind, 'apps', r))
  || isKind(props.kind, 'batch', 'jobs') || isKind(props.kind, 'batch', 'cronjobs')
const pod = isPod
  ? usePodDetails(computed(() => props.cluster), computed(() => props.row.namespace ?? ''), computed(() => props.row.name), computed(() => props.row.rv))
  : null

// Pods behind this object: a workload's/Service's (selector) or a Node's.
const relatedMode: 'node' | 'selector' | null =
  isKind(props.kind, '', 'nodes') ? 'node'
    : (['deployments', 'statefulsets', 'daemonsets', 'replicasets'].some((r) => isKind(props.kind, 'apps', r))
      || isKind(props.kind, 'batch', 'jobs') || isKind(props.kind, '', 'services')) ? 'selector' : null

const dataResource = computed(() =>
  isKind(props.kind, '', 'configmaps') ? 'configmaps' : isKind(props.kind, '', 'secrets') ? 'secrets' : null)

// Events of this object, live.
const eventsRef = ref<resources.Ref>({ group: '', version: 'v1', resource: 'events', namespaced: true })
// Via string computeds so a row update (new object, same name) doesn't
// restart the events watch.
const rowName = computed(() => props.row.name)
const rowNamespace = computed(() => (props.kind.namespaced ? (props.row.namespace ?? '') : ''))
const eventsQuery = computed<resources.Query>(() => ({
  namespace: rowNamespace.value,
  labelSelector: '',
  fieldSelector: `involvedObject.name=${rowName.value},involvedObject.kind=${props.kind.kind}`,
}))
const ev = useResourceWatch(computed(() => props.cluster), eventsRef, eventsQuery)
const events = computed(() => {
  const idx = (n: string) => ev.columns.value.findIndex((c) => c.name.toLowerCase() === n)
  const [iType, iReason, iMsg, iSeen] = ['type', 'reason', 'message', 'last seen'].map(idx)
  return ev.rows.value
    .map((r) => ({
      uid: r.uid,
      type: cell(r.cells[iType]),
      reason: cell(r.cells[iReason]),
      message: cell(r.cells[iMsg]),
      seen: cell(r.cells[iSeen]),
      ts: r.created ? Date.parse(r.created) : 0,
    }))
    .sort((a, b) => b.ts - a.ts)
})

// Edit/Delete live as header icons; the rest as buttons.
// Logs/Shell/Edit/Delete live as header icons; the rest as buttons below.
const HEADER_ACTIONS = ['copy', 'edit', 'delete', 'logs', 'shell']
// Everything else (node shell, cordon, drain, scale, restart) also lives in the
// header as icons, after Logs/Shell.
const acts = computed(() => rowActions(props.cluster, props.kind, props.row))
const quick = computed(() => acts.value.filter((a) => !HEADER_ACTIONS.includes(a)))
const hasAction = (a: RowAction) => acts.value.includes(a)

// Logs/Shell container picker: hover the icon to choose a container when the
// pod has more than one. With a single container, a click goes straight in.
const containers = computed(() => {
  const d = pod?.details.value
  return d ? [...(d.initContainers ?? []), ...(d.containers ?? [])] : []
})
const runningContainers = computed(() => containers.value.filter((c) => c.state === 'running'))
const menuOpen = ref<'logs' | 'shell' | null>(null)
let menuTimer = 0
function hoverMenu(which: 'logs' | 'shell' | null) {
  clearTimeout(menuTimer)
  if (which) menuOpen.value = which
  else menuTimer = window.setTimeout(() => (menuOpen.value = null), 180) // forgiving when moving into the menu
}
function openLogs() {
  if (containers.value.length === 1) emit('container', 'logs', containers.value[0].name, props.row)
  else emit('action', 'logs', props.row) // all containers, or details not loaded yet
}
function openShell() {
  const list = runningContainers.value
  if (list.length === 1) emit('container', 'shell', list[0].name, props.row)
  else if (!containers.value.length) emit('action', 'shell', props.row)
  else menuOpen.value = 'shell'
}
function pick(action: ContainerAction, container: string) {
  menuOpen.value = null
  emit('container', action, container, props.row)
}
const dotClass = (c: { state: string; ready: boolean; stateReason: string }) =>
  c.state === 'running' ? (c.ready ? 'bg-emerald-500' : 'bg-amber-500')
    : c.state === 'waiting' && /BackOff|Err/.test(c.stateReason) ? 'bg-rose-500'
      : c.state === 'terminated' ? 'bg-zinc-500' : 'bg-amber-500'

// Copy the object's name from the header; the icon turns into a check briefly.
const copied = ref(false)
let copiedTimer = 0
const objRef = computed(() => ({ kind: props.kind.kind, name: props.row.name, namespace: props.row.namespace ?? '' }))
const pinned = computed(() => isPinned(props.cluster, objRef.value))
async function copyName() {
  await ClipboardSetText(props.row.name)
  copied.value = true
  clearTimeout(copiedTimer)
  copiedTimer = window.setTimeout(() => (copied.value = false), 1500)
}
onBeforeUnmount(() => clearTimeout(copiedTimer))

// Drag the left edge to resize; double-click it to restore the default width.
const panel = usePanelWidth(isPod ? 'details-pod' : 'details', isPod ? 560 : 480)
const canDelete = computed(() => acts.value.includes('delete'))
</script>

<template>
  <aside class="side-panel relative flex h-full shrink-0 flex-col border-l border-zinc-800 bg-zinc-925" :style="{ width: `${panel.width.value}px` }">
    <div
      class="absolute inset-y-0 -left-1 z-20 w-2 cursor-col-resize transition-colors hover:bg-sky-500/40"
      :class="panel.dragging.value && 'bg-sky-500/60'"
      :title="tr('Arraste para redimensionar (duplo clique: tamanho padrão)')"
      @mousedown="panel.start" @dblclick="panel.reset"
    />
    <!-- Header -->
    <header class="flex h-12 shrink-0 items-center gap-2 border-b border-zinc-800 px-4">
      <button v-if="back" class="icon-btn -ml-2" :title="tr('Voltar para {a}', { a: back })" @click="emit('back')"><Icon name="back" :size="15" /></button>
      <div class="flex min-w-0 flex-1 items-center gap-1">
        <h2 class="min-w-0 truncate text-[0.8125rem] text-zinc-100 select-text" :title="row.name">
          <span class="font-semibold">{{ kind.kind }}:</span> {{ row.name }}
        </h2>
        <button
          class="grid h-6 w-6 shrink-0 place-items-center rounded-md hover:bg-zinc-800"
          :class="copied ? 'text-emerald-400' : 'text-zinc-500 hover:text-zinc-100'"
          :title="copied ? tr('Copiado') : tr('Copiar nome')" @click="copyName"
        ><Icon :name="copied ? 'check' : 'copy'" :size="13" /></button>
        <button
          class="shrink-0 rounded p-1 hover:bg-zinc-800" :class="pinned ? 'text-amber-300' : 'text-zinc-500 hover:text-zinc-200'"
          :title="pinned ? tr('Desafixar') : tr('Fixar no menu lateral')" @click="togglePin(cluster, objRef)"
        ><Icon name="pin" :size="13" /></button>
      </div>
      <span v-if="gone" class="rounded bg-rose-500/15 px-1.5 py-0.5 text-[0.625rem] text-rose-300">{{ tr('excluído') }}</span>
      <div v-if="hasAction('logs')" class="relative" @mouseenter="containers.length > 1 && hoverMenu('logs')" @mouseleave="hoverMenu(null)">
        <button class="icon-btn" :class="menuOpen === 'logs' && 'bg-zinc-800 text-zinc-100'" :title="tr('Logs')" @click="openLogs">
          <Icon name="logs" :size="15" />
        </button>
        <div v-if="menuOpen === 'logs'" class="menu">
          <div class="menu-title">{{ tr('Logs') }}</div>
          <button class="menu-item" @click="menuOpen = null; emit('action', 'logs', row)">
            <span class="w-2" /> {{ tr('Todos os containers') }} <span class="ml-auto text-zinc-500">{{ containers.length }}</span>
          </button>
          <div class="my-1 border-t border-zinc-800" />
          <div v-for="c in containers" :key="c.name" class="group flex items-center">
            <button class="menu-item min-w-0 flex-1" @click="pick('logs', c.name)">
              <span class="h-2 w-2 shrink-0 rounded-[2px]" :class="dotClass(c)" />
              <span class="truncate font-mono">{{ c.name }}</span>
              <span v-if="c.init" class="rounded bg-zinc-800 px-1 text-[0.625rem] text-zinc-400">{{ tr('init') }}</span>
            </button>
            <button
              v-if="c.restartCount" class="mr-1 shrink-0 rounded px-1.5 py-0.5 text-[0.625rem] text-amber-300 hover:bg-zinc-800"
              :title="tr('Logs da execução que caiu ({a} reinícios)', { a: c.restartCount })" @click="pick('previous', c.name)"
            >{{ tr('anterior') }}</button>
          </div>
        </div>
      </div>
      <div v-if="hasAction('shell')" class="relative" @mouseenter="runningContainers.length > 1 && hoverMenu('shell')" @mouseleave="hoverMenu(null)">
        <button class="icon-btn" :class="menuOpen === 'shell' && 'bg-zinc-800 text-zinc-100'" :title="tr('Shell')" @click="openShell">
          <Icon name="terminal" :size="15" />
        </button>
        <div v-if="menuOpen === 'shell'" class="menu">
          <div class="menu-title">{{ tr('Shell em') }}</div>
          <button v-for="c in runningContainers" :key="c.name" class="menu-item" @click="pick('shell', c.name)">
            <span class="h-2 w-2 shrink-0 rounded-[2px]" :class="dotClass(c)" />
            <span class="truncate font-mono">{{ c.name }}</span>
          </button>
          <p v-if="!runningContainers.length" class="px-3 py-2 text-zinc-500">{{ tr('Nenhum container em execução.') }}</p>
        </div>
      </div>
      <button
        v-for="a in quick" :key="a" class="icon-btn" :class="dangerous.has(a) && 'hover:!text-rose-300'"
        :title="tr(actionLabel[a])" @click="emit('action', a, row)"
      ><Icon :name="actionIcon[a] ?? 'chevron'" :size="15" /></button>
      <span v-if="quick.length" class="mx-0.5 h-4 w-px bg-zinc-800" />
      <button v-if="peek" class="icon-btn" :title="tr('Abrir {a} na lista', { a: kind.kind })" @click="emit('open')"><Icon name="list" :size="15" /></button>
      <button class="icon-btn" :title="tr('Editar YAML')" @click="emit('action', 'edit', row)">
        <svg width="15" height="15" viewBox="0 0 16 16" fill="currentColor"><path d="M11.2 1.8a1.5 1.5 0 0 1 2.1 0l.9.9a1.5 1.5 0 0 1 0 2.1L5.5 13.5 2 14l.5-3.5z" /></svg>
      </button>
      <button v-if="canDelete" class="icon-btn hover:!text-rose-300" :title="tr('Excluir')" @click="emit('action', 'delete', row)">
        <svg width="15" height="15" viewBox="0 0 16 16" fill="currentColor"><path d="M6 1.5h4l.5 1H14v1.5H2V2.5h3.5zM3.2 5h9.6l-.7 9.1a1 1 0 0 1-1 .9H4.9a1 1 0 0 1-1-.9z" /></svg>
      </button>
      <button class="icon-btn" :title="tr('Fechar (Esc)')" @click="emit('close')"><Icon name="close" :size="14" /></button>
    </header>

    <div class="min-h-0 flex-1 overflow-auto">

      <div v-if="pod?.details.value?.diagnoses?.length" class="border-b border-zinc-800/70 px-4 py-3">
        <PodDiagnoses :items="pod.details.value.diagnoses" @previous-logs="emit('container', 'previous', $event, row)" />
      </div>
      <p v-if="pod?.error.value" class="border-b border-zinc-800/70 px-4 py-2 text-xs text-rose-300">{{ pod.error.value }}</p>
      <PodLogTail
        v-if="isPod && row.namespace && containers.length" :cluster="cluster" :namespace="row.namespace" :pod="row.name"
        :containers="containers.map((c) => c.name)" @open="(c) => emit('container', 'logs', c, row)"
      />

      <section v-if="usage && !isPod" class="grid grid-cols-2 gap-2 border-b border-zinc-800/70 px-4 py-3">
        <div class="rounded-lg border border-zinc-800 bg-zinc-900/60 p-3">
          <div class="text-xs text-zinc-500">{{ tr('CPU') }}</div>
          <div class="mt-1 font-mono text-lg text-zinc-100">{{ cpu(usage.cpu) }}</div>
        </div>
        <div class="rounded-lg border border-zinc-800 bg-zinc-900/60 p-3">
          <div class="text-xs text-zinc-500">{{ tr('Memória') }}</div>
          <div class="mt-1 font-mono text-lg text-zinc-100">{{ bytes(usage.memory) }}</div>
        </div>
      </section>

      <!-- Properties -->
      <section class="border-b border-zinc-800/70 px-4 pt-4 pb-2">
        <h3 class="mb-2 text-sm font-semibold text-zinc-100">{{ tr('Properties') }}</h3>
        <div class="text-xs">
          <div class="prop">
            <span class="prop-k">{{ tr('Created') }}</span>
            <span class="prop-v">{{ tr('{a} atrás', { a: age(created, now) }) }} <span class="text-zinc-500">({{ created ? new Date(created).toLocaleString() : '' }})</span></span>
          </div>
          <div class="prop"><span class="prop-k">{{ tr('Name') }}</span><span class="prop-v font-mono select-text">{{ row.name }}</span></div>
          <div v-if="row.namespace" class="prop">
            <span class="prop-k">{{ tr('Namespace') }}</span>
            <span class="prop-v"><button class="text-sky-400 hover:underline" @click="emit('navigate', { kind: 'Namespace', search: row.namespace })">{{ row.namespace }}</button></span>
          </div>
          <div class="prop">
            <span class="prop-k">{{ tr('Labels') }}</span>
            <span class="prop-v">
              <button v-if="labels.length" class="flex items-center gap-1 text-zinc-300 hover:text-zinc-100" @click="labelsOpen = !labelsOpen">
                {{ labels.length }} Label{{ labels.length > 1 ? 's' : '' }}
                <Icon name="chevron" :size="11" class="transition-transform" :class="labelsOpen && 'rotate-90'" />
              </button>
              <span v-else class="text-zinc-600">—</span>
              <span v-if="labelsOpen" class="mt-1.5 flex flex-wrap gap-1">
                <span v-for="[k, v] in labels" :key="k" class="rounded bg-zinc-800 px-1.5 py-0.5 font-mono text-[0.6875rem] text-zinc-300 select-text">{{ k }}={{ v }}</span>
              </span>
            </span>
          </div>
          <div v-if="row.owner" class="prop">
            <span class="prop-k">{{ tr('Controlled By') }}</span>
            <span class="prop-v">
              {{ row.owner.kind }}
              <button class="text-sky-400 hover:underline" @click="emit('navigate', { kind: row.owner.kind, search: row.owner.name, namespace: row.namespace })">{{ row.owner.name }}</button>
            </span>
          </div>
          <div v-for="p in isPod ? [] : extraProps" :key="p.name" class="prop">
            <span class="prop-k truncate" :title="p.name">{{ p.name }}</span>
            <span class="prop-v break-all select-text" :class="STATUS_COLUMNS.has(p.name) ? toneClass[statusTone(p.value)] : ''">{{ p.value }}</span>
          </div>
          <div class="prop border-none"><span class="prop-k">{{ tr('UID') }}</span><span class="prop-v font-mono text-[0.6875rem] text-zinc-500 select-text">{{ row.uid }}</span></div>
        </div>
      </section>

      <PodSection
        v-if="pod?.details.value && row.namespace" :cluster="cluster" :namespace="row.namespace" :name="row.name" :details="pod.details.value"
        @navigate="emit('navigate', $event)" @container="(a, c) => emit('container', a, c, row)"
      />

      <RolloutSection
        v-if="kind.group === 'apps' && kind.resource === 'deployments' && row.namespace"
        :cluster="cluster" :namespace="row.namespace" :name="row.name" :rv="row.rv"
      />

      <ServiceEndpoints
        v-if="isKind(kind, '', 'services') && row.namespace"
        :cluster="cluster" :namespace="row.namespace" :name="row.name" :rv="row.rv" @navigate="emit('navigate', $event)"
      />

      <IngressRules
        v-if="isKind(kind, 'networking.k8s.io', 'ingresses') && row.namespace"
        :cluster="cluster" :namespace="row.namespace" :name="row.name" :rv="row.rv" @navigate="emit('navigate', $event)"
      />

      <EnvSection
        v-if="(isPod || hasTemplate) && row.namespace" :pod="isPod" :kind="kind"
        :cluster="cluster" :namespace="row.namespace" :name="row.name" :rv="row.rv" @navigate="emit('navigate', $event)"
      />

      <RelatedPods v-if="relatedMode" :cluster="cluster" :kind="kind" :row="row" :mode="relatedMode" @navigate="emit('navigate', $event)" />

      <!-- Data (ConfigMap / Secret) -->
      <div v-if="dataResource && row.namespace" class="border-b border-zinc-800/70 px-4 py-4">
        <DataSection :cluster="cluster" :resource="dataResource" :namespace="row.namespace" :name="row.name" :rv="row.rv" />
      </div>

      <!-- Events -->
      <section class="px-4 py-4 text-xs">
        <h3 class="mb-3 flex items-center gap-2 text-sm font-semibold text-zinc-100">
          {{ tr('Events') }} <span class="rounded-full bg-zinc-800 px-1.5 text-[0.625rem] font-normal text-zinc-400">{{ events.length }}</span>
          <span v-if="ev.loading.value" class="animate-pulse text-xs font-normal text-zinc-500">{{ tr('carregando…') }}</span>
        </h3>
        <p v-if="!events.length && !ev.loading.value" class="text-zinc-500">{{ tr('Nenhum evento encontrado.') }}</p>
        <ul class="space-y-2">
          <li v-for="e in events" :key="e.uid" class="rounded-lg border-l-2 bg-zinc-900/60 px-3 py-2" :class="e.type === 'Warning' ? 'border-amber-500' : 'border-zinc-700'">
            <div class="flex items-center gap-2">
              <span class="font-medium" :class="e.type === 'Warning' ? 'text-amber-300' : 'text-zinc-200'">{{ e.reason }}</span>
              <span class="ml-auto text-[0.6875rem] text-zinc-500">{{ e.seen }}</span>
            </div>
            <p class="mt-1 break-words text-zinc-400 select-text">{{ e.message }}</p>
          </li>
        </ul>
      </section>
    </div>
  </aside>
</template>

<style scoped>
@reference "../style.css";
.menu { @apply absolute top-full right-0 z-40 mt-1 w-64 rounded-lg border border-zinc-800 bg-zinc-900 py-1 text-xs shadow-2xl shadow-black/50; }
.menu-title { @apply px-3 pt-1 pb-1.5 text-[0.6875rem] text-zinc-500; }
.menu-item { @apply flex w-full items-center gap-2 px-3 py-1.5 text-left text-zinc-200 hover:bg-zinc-800; }
.icon-btn { @apply grid h-7 w-7 place-items-center rounded-md text-zinc-400 hover:bg-zinc-800 hover:text-zinc-100; }
.prop { @apply grid grid-cols-[130px_1fr] gap-3 border-b border-zinc-800/60 py-2.5; }
.prop-k { @apply text-zinc-500; }
.prop-v { @apply min-w-0 text-zinc-200; }
</style>
