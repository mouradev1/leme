<script setup lang="ts">
/**
 * Live list of the pods behind an object: a workload's or Service's pods (by
 * its selector) or the pods scheduled on a Node (spec.nodeName). One small
 * filtered watch, only while the panel is open.
 *
 * Pods can be selected (one by one, all, or all Completed / with errors) and
 * deleted together, with the usual confirmation (cluster name in production).
 */
import { tr } from '@/lib/i18n'
import { computed, inject, ref, watch } from 'vue'
import { Delete, PodSelector } from '../../wailsjs/go/api/ResourceAPI'
import type { resources } from '../../wailsjs/go/models'
import { useResourceWatch } from '@/composables/useResourceWatch'
import { errMsg } from '@/lib/bridge'
import { cell } from '@/lib/format'
import { statusTone, toneClass } from '@/lib/status'
import type { NavigateTarget, Row } from '@/lib/types'
import { confirmKey, toastKey } from '@/lib/confirm'
import { isReadOnly } from '@/lib/guard'

const props = defineProps<{ cluster: string; kind: resources.Kind; row: Row; mode: 'node' | 'selector' }>()
const emit = defineEmits<{ navigate: [NavigateTarget] }>()

const MAX = 200
const podsRef = ref<resources.Ref>({ group: '', version: 'v1', resource: 'pods', namespaced: true })
const selector = ref('')
const selectorError = ref('')

// Workload selectors are immutable; a Service's can change, so re-read it when
// the Service itself changes.
async function loadSelector() {
  if (props.mode !== 'selector') return
  try {
    const ref = { group: props.kind.group, version: props.kind.version, resource: props.kind.resource, namespaced: props.kind.namespaced }
    selector.value = await PodSelector(props.cluster, ref, props.row.namespace ?? '', props.row.name)
    selectorError.value = ''
  } catch (e) {
    selectorError.value = errMsg(e)
  }
}
watch(() => (props.kind.resource === 'services' ? props.row.rv : ''), loadSelector, { immediate: true })

// Built from string computeds: props.row is replaced on every update of the
// object, and a new query object would restart the watch each time.
const name = computed(() => props.row.name)
const namespace = computed(() => props.row.namespace ?? '')
const ready = computed(() => props.mode === 'node' || !!selector.value)
const query = computed<resources.Query>(() =>
  props.mode === 'node'
    ? { namespace: '', labelSelector: '', fieldSelector: `spec.nodeName=${name.value}` }
    : { namespace: namespace.value, labelSelector: selector.value, fieldSelector: '' })
const w = useResourceWatch(computed(() => props.cluster), computed(() => (ready.value ? podsRef.value : null)), query)

const pods = computed(() => {
  const idx = (n: string) => w.columns.value.findIndex((c) => c.name === n)
  const [iReady, iStatus, iRestarts, iNode] = ['Ready', 'Status', 'Restarts', 'Node'].map(idx)
  return w.rows.value
    .map((r) => ({
      uid: r.uid,
      name: r.name,
      namespace: r.namespace ?? '',
      ready: cell(r.cells[iReady]),
      status: cell(r.cells[iStatus]),
      restarts: cell(r.cells[iRestarts]).replace(/ \(.*\)$/, ''), // "3 (2m ago)" → "3"
      node: cell(r.cells[iNode]),
    }))
    .sort((a, b) => a.namespace.localeCompare(b.namespace) || a.name.localeCompare(b.name))
})
const shown = computed(() => pods.value.slice(0, MAX))
const readyCount = computed(() => pods.value.filter((p) => {
  const [a, b] = p.ready.split('/')
  return a && a === b && p.status === 'Running'
}).length)

const open = (p: { name: string; namespace: string }) => emit('navigate', { kind: 'Pod', search: p.name, namespace: p.namespace })

// ---- Selection and bulk delete ----------------------------------------------
const confirm = inject(confirmKey)
const toast = inject(toastKey, () => {})
const canDelete = computed(() => !isReadOnly(props.cluster))
const picked = ref(new Set<string>())
// Pods that went away drop out of the selection.
const selected = computed(() => pods.value.filter((p) => picked.value.has(p.uid)))
watch(pods, () => {
  if (picked.value.size && selected.value.length !== picked.value.size) picked.value = new Set(selected.value.map((p) => p.uid))
})
const isDone = (s: string) => statusTone(s) === 'muted'
const isBad = (s: string) => statusTone(s) === 'bad'
const doneCount = computed(() => pods.value.filter((p) => isDone(p.status)).length)
const badCount = computed(() => pods.value.filter((p) => isBad(p.status)).length)
const allShown = computed(() => shown.value.length > 0 && shown.value.every((p) => picked.value.has(p.uid)))

function toggle(uid: string) {
  const next = new Set(picked.value)
  if (next.has(uid)) next.delete(uid)
  else next.add(uid)
  picked.value = next
}
function toggleAll() {
  picked.value = allShown.value ? new Set() : new Set(shown.value.map((p) => p.uid))
}
function pickWhere(test: (status: string) => boolean) {
  picked.value = new Set(pods.value.filter((p) => test(p.status)).map((p) => p.uid))
}

// At most `size` requests at a time: deleting hundreds of pods must not flood
// the API server.
async function inBatches<T>(items: T[], size: number, run: (item: T) => Promise<unknown>) {
  const out: PromiseSettledResult<unknown>[] = []
  for (let i = 0; i < items.length; i += size) out.push(...await Promise.allSettled(items.slice(i, i + size).map(run)))
  return out
}

function deleteSelected() {
  const list = selected.value.slice()
  if (!list.length) return
  const where = props.mode === 'node' ? tr(' do node {a}', { a: props.row.name }) : ''
  confirm?.(tr('Excluir {n} pod(s){w}?', { n: list.length, w: where }), async () => {
    const res = await inBatches(list, 10, (p) => Delete(props.cluster, podsRef.value, p.namespace, p.name, false))
    const failed = res.filter((r): r is PromiseRejectedResult => r.status === 'rejected')
    picked.value = new Set()
    toast(failed.length
      ? tr('{a} excluído(s), {b} falha(s): {c}', { a: list.length - failed.length, b: failed.length, c: errMsg(failed[0].reason) })
      : tr('{a} excluído(s)', { a: list.length }))
  }, true)
}
</script>

<template>
  <section class="border-b border-zinc-800/70 px-4 py-4 text-xs">
    <h3 class="mb-2 flex items-center gap-2 text-sm font-semibold text-zinc-100">
      {{ tr('Pods') }} <span class="rounded-full bg-zinc-800 px-1.5 text-[0.625rem] font-normal text-zinc-400">{{ pods.length }}</span>
      <span v-if="pods.length" class="text-[0.6875rem] font-normal text-zinc-500">{{ tr('{n} prontos', { n: readyCount }) }}</span>
      <span v-if="w.loading.value" class="animate-pulse text-xs font-normal text-zinc-500">{{ tr('carregando…') }}</span>
    </h3>
    <div v-if="canDelete && pods.length" class="mb-2 flex flex-wrap items-center gap-2 text-[0.6875rem] text-zinc-500">
      <template v-if="selected.length">
        <span class="text-zinc-300">{{ tr('{n} selecionado(s)', { n: selected.length }) }}</span>
        <button class="hover:text-zinc-200 hover:underline" @click="picked = new Set()">{{ tr('Limpar') }}</button>
        <button class="ml-auto rounded border border-rose-900 px-2 py-0.5 text-rose-300 hover:bg-rose-950" @click="deleteSelected">
          {{ tr('Excluir {n}', { n: selected.length }) }}
        </button>
      </template>
      <template v-else>
        <span>{{ tr('Selecionar:') }}</span>
        <button v-if="doneCount" class="hover:text-zinc-200 hover:underline" @click="pickWhere(isDone)">{{ tr('concluídos ({n})', { n: doneCount }) }}</button>
        <button v-if="badCount" class="hover:text-zinc-200 hover:underline" @click="pickWhere(isBad)">{{ tr('com erro ({n})', { n: badCount }) }}</button>
        <button class="hover:text-zinc-200 hover:underline" @click="pickWhere(() => true)">{{ tr('todos ({n})', { n: pods.length }) }}</button>
      </template>
    </div>
    <p v-if="selectorError || w.error.value" class="text-rose-300">{{ selectorError || w.error.value }}</p>
    <p v-else-if="!pods.length && !w.loading.value && ready" class="text-zinc-500">{{ tr('Nenhum pod.') }}</p>
    <table v-if="pods.length" class="w-full">
      <thead class="text-left text-[0.6875rem] text-zinc-500">
        <tr>
          <th v-if="canDelete" class="w-5 py-1 pr-1">
            <input type="checkbox" class="h-3.5 w-3.5 cursor-pointer accent-sky-500" :checked="allShown" :title="tr('Selecionar todos')" @change="toggleAll" />
          </th>
          <th class="py-1 pr-2 font-normal">{{ tr('Nome') }}</th>
          <th class="px-2 font-normal">{{ tr('Ready') }}</th>
          <th class="px-2 font-normal">{{ tr('Status') }}</th>
          <th class="px-2 text-right font-normal">{{ tr('Reinícios') }}</th>
          <th class="pl-2 font-normal">{{ mode === 'node' ? 'Namespace' : 'Node' }}</th>
        </tr>
      </thead>
      <tbody>
        <tr v-for="p in shown" :key="p.uid" class="border-t border-zinc-800/60" :class="picked.has(p.uid) && 'bg-sky-500/10'">
          <td v-if="canDelete" class="py-1.5 pr-1">
            <input type="checkbox" class="h-3.5 w-3.5 cursor-pointer accent-sky-500" :checked="picked.has(p.uid)" @change="toggle(p.uid)" />
          </td>
          <td class="max-w-0 truncate py-1.5 pr-2" :title="p.name">
            <button class="text-sky-400 hover:underline" @click="open(p)">{{ p.name }}</button>
          </td>
          <td class="px-2 font-mono text-zinc-300">{{ p.ready }}</td>
          <td class="px-2 whitespace-nowrap" :class="toneClass[statusTone(p.status)]">{{ p.status }}</td>
          <td class="px-2 text-right font-mono" :class="p.restarts !== '0' ? 'text-amber-300' : 'text-zinc-400'">{{ p.restarts }}</td>
          <td class="max-w-[120px] truncate pl-2 text-zinc-400" :title="mode === 'node' ? p.namespace : p.node">
            <button
              v-if="mode !== 'node' && p.node" class="hover:text-sky-400 hover:underline"
              @click="emit('navigate', { kind: 'Node', search: p.node })"
            >{{ p.node }}</button>
            <span v-else>{{ mode === 'node' ? p.namespace : '' }}</span>
          </td>
        </tr>
      </tbody>
    </table>
    <p v-if="pods.length > MAX" class="mt-2 text-zinc-500">{{ tr('mostrando {a} de {b}', { a: MAX, b: pods.length }) }}</p>
  </section>
</template>
