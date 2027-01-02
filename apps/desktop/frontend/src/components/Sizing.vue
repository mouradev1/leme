<script setup lang="ts">
/** What each workload reserves against what it really uses. Read only. */
import { computed, ref, shallowRef, watch } from 'vue'
import { PodSizes } from '../../wailsjs/go/api/ResourceAPI'
import { tr } from '@/lib/i18n'
import { errMsg } from '@/lib/bridge'
import { bytes, cpu } from '@/lib/format'
import { peak, summarize, type PodSize, type Used, type Verdict, type Workload } from '@/lib/sizing'
import { useMetrics } from '@/composables/useMetrics'
import { usePolling } from '@/lib/visibility'
import { useClusters } from '@/stores/clusters'
import type { NavigateTarget } from '@/lib/types'
import NamespaceSelect from './NamespaceSelect.vue'
import SearchBox from './SearchBox.vue'

const props = withDefaults(defineProps<{ cluster: string; focused?: boolean }>(), { focused: true })
const emit = defineEmits<{ navigate: [NavigateTarget] }>()

const store = useClusters()
const session = computed(() => store.sessions[props.cluster])
const namespaces = computed(() => session.value?.namespaces ?? [])
const selected = computed({
  get: () => session.value?.selectedNamespaces ?? [],
  set: (v: string[]) => store.setNamespaces(props.cluster, v),
})
const ns = computed(() => (selected.value.length === 1 ? selected.value[0] : ''))

const pods = shallowRef<PodSize[]>([])
const loading = ref(true)
const error = ref('')
async function load() {
  const [c, n] = [props.cluster, ns.value]
  try {
    const list = await PodSizes(c, n)
    if (c !== props.cluster || n !== ns.value) return // the filter moved on
    pods.value = list ?? []
    error.value = ''
  } catch (e) {
    error.value = errMsg(e)
  }
  loading.value = false
}
watch([() => props.cluster, ns], () => { loading.value = true; void load() }, { immediate: true })
usePolling(load, 60_000)

const { usage, available } = useMetrics(computed(() => props.cluster), ref('pods'), ns)
const highest = shallowRef(new Map<string, Used>())
watch([() => props.cluster, ns], () => (highest.value = new Map()))
watch(usage, (u) => (highest.value = peak(highest.value, u)), { immediate: true })

const all = computed(() => {
  const only = new Set(selected.value)
  return summarize(only.size > 1 ? pods.value.filter((p) => only.has(p.namespace)) : pods.value, highest.value)
})
const totals = computed(() => {
  const t = { cpuRequest: 0, cpuUsed: 0, memRequest: 0, memUsed: 0 }
  for (const w of all.value) {
    t.cpuRequest += w.cpuRequest; t.cpuUsed += w.cpuUsed; t.memRequest += w.memRequest; t.memUsed += w.memUsed
  }
  return t
})

const LABEL: Record<Verdict, string> = {
  oom: 'Perto do limite', over: 'Usa mais que o reservado', norequest: 'Sem reserva',
  idle: 'Reserva sobrando', ok: 'Ajustado', unknown: 'Sem medição',
}
const TONE: Record<Verdict, string> = {
  oom: 'text-rose-400', over: 'text-amber-400', norequest: 'text-amber-400',
  idle: 'text-sky-300', ok: 'text-zinc-500', unknown: 'text-zinc-600',
}
const HELP: Record<Verdict, string> = {
  oom: 'Um pod passou de 85% do limite de memória: risco de OOMKilled',
  over: 'Usa mais memória do que reservou: pode ser despejado se o node apertar',
  norequest: 'Sem requests de CPU ou memória: o agendador não sabe quanto ele precisa',
  idle: 'Usa menos de 30% do que reserva: dá para reduzir o request',
  ok: '', unknown: '',
}

const search = ref('')
const only = ref<Verdict | ''>('')
const counts = computed(() => (['oom', 'over', 'norequest', 'idle'] as Verdict[]).map((v) => [v, all.value.filter((w) => w.verdict === v).length] as const))
const shown = computed(() => {
  const q = search.value.trim().toLowerCase()
  return all.value.filter((w) => (!only.value || w.verdict === only.value) && (!q || `${w.namespace} ${w.kind} ${w.name}`.toLowerCase().includes(q)))
})

const share = (used: number, reserved: number) => (reserved ? `${Math.round((used / reserved) * 100)}%` : '—')
const open = (w: Workload) => emit('navigate', { kind: w.kind, search: w.name, namespace: w.namespace, open: true })
</script>

<template>
  <div class="flex h-full min-w-0 flex-col">
    <div class="flex flex-wrap items-center gap-2 border-b border-zinc-800/80 px-4 py-2.5">
      <h1 class="text-[0.9375rem] font-semibold text-zinc-100">{{ tr('Consumo') }}</h1>
      <span v-if="loading" class="h-3 w-3 animate-spin rounded-full border-2 border-zinc-600 border-t-sky-400" />
      <div class="flex flex-wrap items-center gap-1">
        <button
          v-for="[v, n] in counts" :key="v" class="rounded border px-2 py-0.5 text-xs tabular-nums"
          :class="only === v ? 'border-sky-600 bg-sky-500/15 text-sky-200' : 'border-zinc-800 text-zinc-400 hover:border-zinc-600 hover:text-zinc-200'"
          :title="tr(HELP[v])" @click="only = only === v ? '' : v"
        >{{ tr(LABEL[v]) }} <span :class="n ? TONE[v] : 'text-zinc-500'">{{ n }}</span></button>
      </div>
      <div class="ml-auto flex min-w-[300px] flex-1 flex-wrap items-center justify-end gap-2">
        <NamespaceSelect v-model="selected" :options="namespaces" :projects="session?.projects" @open="store.refreshNamespaces(cluster)" />
        <div class="flex max-w-md min-w-44 flex-1"><SearchBox v-model="search" :shortcut="focused" :placeholder="tr('Buscar…')" /></div>
      </div>
    </div>

    <p v-if="error" class="border-b border-rose-900/50 bg-rose-950/40 px-4 py-1.5 text-xs text-rose-300">{{ error }}</p>
    <p v-if="!available" class="px-4 py-10 text-center text-sm text-zinc-500">{{ tr('Instale o metrics-server para ver uso em tempo real.') }}</p>
    <template v-else>
      <div class="flex flex-wrap gap-x-8 gap-y-1 border-b border-zinc-800/80 px-4 py-2 text-xs text-zinc-400">
        <span>CPU: <b class="text-zinc-100">{{ cpu(totals.cpuUsed) }}</b> {{ tr('usados de {a} reservados', { a: cpu(totals.cpuRequest) }) }}</span>
        <span>{{ tr('Memória') }}: <b class="text-zinc-100">{{ bytes(totals.memUsed) }}</b> {{ tr('usados de {a} reservados', { a: bytes(totals.memRequest) }) }}</span>
        <span class="ml-auto text-zinc-500">{{ tr('Uso: o maior valor visto desde que esta tela foi aberta.') }}</span>
      </div>
      <div class="min-h-0 flex-1 overflow-auto">
        <table class="w-full text-[0.8125rem]">
          <thead class="sticky top-0 bg-zinc-925 text-left text-[0.6875rem] font-medium text-zinc-400">
            <tr class="border-b border-zinc-800">
              <th class="px-4 py-2.5">{{ tr('Aplicação') }}</th><th class="px-3">{{ tr('Situação') }}</th><th class="px-3 text-right">Pods</th>
              <th class="px-3 text-right">{{ tr('CPU reservada') }}</th><th class="px-3 text-right">{{ tr('CPU usada') }}</th>
              <th class="px-3 text-right">{{ tr('Memória reservada') }}</th><th class="px-3 text-right">{{ tr('Memória usada') }}</th>
              <th class="px-3 text-right" :title="tr('Do pod que está mais perto do seu limite de memória')">{{ tr('Do limite') }}</th>
            </tr>
          </thead>
          <tbody>
            <tr v-for="w in shown" :key="w.key" class="cursor-pointer border-b border-zinc-800/50 hover:bg-zinc-800/40" @click="open(w)">
              <td class="max-w-80 px-4 py-2">
                <div class="truncate text-zinc-100" :title="w.name">{{ w.name }}</div>
                <div class="truncate text-[0.6875rem] text-zinc-500">{{ w.kind }} · {{ w.namespace }}</div>
              </td>
              <td class="px-3 whitespace-nowrap" :class="TONE[w.verdict]" :title="tr(HELP[w.verdict])">{{ tr(LABEL[w.verdict]) }}</td>
              <td class="px-3 text-right tabular-nums">{{ w.pods }}</td>
              <td class="px-3 text-right text-zinc-400 tabular-nums">{{ w.cpuRequest ? cpu(w.cpuRequest) : '—' }}</td>
              <td class="px-3 text-right whitespace-nowrap tabular-nums">{{ w.verdict === 'unknown' ? '—' : cpu(w.cpuUsed) }} <span class="text-[0.6875rem] text-zinc-500">{{ share(w.cpuUsed, w.cpuRequest) }}</span></td>
              <td class="px-3 text-right text-zinc-400 tabular-nums">{{ w.memRequest ? bytes(w.memRequest) : '—' }}</td>
              <td class="px-3 text-right whitespace-nowrap tabular-nums">{{ w.verdict === 'unknown' ? '—' : bytes(w.memUsed) }} <span class="text-[0.6875rem] text-zinc-500">{{ share(w.memUsed, w.memRequest) }}</span></td>
              <td class="px-3 text-right tabular-nums" :class="w.nearLimit >= 0.85 ? 'text-rose-400' : 'text-zinc-400'">{{ w.nearLimit ? `${Math.round(w.nearLimit * 100)}%` : '—' }}</td>
            </tr>
          </tbody>
        </table>
        <p v-if="!loading && !shown.length" class="py-20 text-center text-sm text-zinc-500">{{ tr('Nada encontrado.') }}</p>
      </div>
    </template>
  </div>
</template>
