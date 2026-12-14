<script setup lang="ts">
/**
 * The environment each container starts with, for a pod or a workload's pod
 * template: ConfigMap values and pod fields resolved, envFrom expanded, the
 * variable that wins on a repeated name marked. Secret values are fetched
 * only when the user asks to see them (same call as the Secret's own panel),
 * kept in memory while this panel is open and never copied unless revealed.
 */
import { computed, ref, watch } from 'vue'
import { GetData, PodEnv, WorkloadEnv } from '../../wailsjs/go/api/ResourceAPI'
import type { pods, resources } from '../../wailsjs/go/models'
import { ClipboardSetText } from '../../wailsjs/runtime/runtime'
import { errMsg } from '@/lib/bridge'
import { tr } from '@/lib/i18n'
import type { NavigateTarget } from '@/lib/types'
import Icon from './Icon.vue'

const props = defineProps<{ cluster: string; namespace: string; name: string; rv: string; pod?: boolean; kind?: resources.Kind }>()
const emit = defineEmits<{ navigate: [NavigateTarget] }>()

const data = ref<pods.ContainerEnv[] | null>(null)
const error = ref('')
const filter = ref('')
const showOverridden = ref(false)

async function load() {
  try {
    data.value = props.pod
      ? await PodEnv(props.cluster, props.namespace, props.name)
      : await WorkloadEnv(props.cluster, props.kind!, props.namespace, props.name)
    error.value = ''
  } catch (e) {
    error.value = errMsg(e)
  }
}
watch(() => [props.cluster, props.namespace, props.name, props.rv], load, { immediate: true })

const containers = computed(() => (data.value ?? []).filter((c) => c.vars.length || c.notes.length))
const total = computed(() => containers.value.reduce((n, c) => n + c.vars.filter((v) => !v.overridden).length, 0))
const visible = (c: pods.ContainerEnv) => {
  const q = filter.value.trim().toLowerCase()
  return c.vars.filter((v) => (showOverridden.value || !v.overridden)
    && (!q || v.name.toLowerCase().includes(q) || v.value.toLowerCase().includes(q) || v.source.toLowerCase().includes(q)))
}

// ---- Secret values, on demand -------------------------------------------------
const secretData = ref<Record<string, Record<string, string>>>({}) // secret name -> key -> value
const shown = ref(new Set<string>()) // "<container>|<var name>"
const secretErr = ref('')
const rowId = (c: pods.ContainerEnv, v: pods.EnvRow) => `${c.container}|${v.name}|${v.source}`
const secretValue = (v: pods.EnvRow) => secretData.value[v.sourceName]?.[v.key]

async function fetchSecrets(names: string[]) {
  secretErr.value = ''
  const missing = [...new Set(names)].filter((n) => n && !secretData.value[n])
  for (const n of missing) {
    try {
      const d = await GetData(props.cluster, 'secrets', props.namespace, n)
      secretData.value = { ...secretData.value, [n]: d.data ?? {} }
    } catch (e) {
      secretErr.value = tr('Não foi possível ler o secret {a}: {b}', { a: n, b: errMsg(e) })
      return false
    }
  }
  return true
}
async function toggleSecret(c: pods.ContainerEnv, v: pods.EnvRow) {
  const id = rowId(c, v)
  if (shown.value.has(id)) {
    shown.value.delete(id)
    return
  }
  if (await fetchSecrets([v.sourceName])) shown.value.add(id)
}
const secretRows = (c: pods.ContainerEnv) => c.vars.filter((v) => v.secret && !v.missing)
const allShown = (c: pods.ContainerEnv) => secretRows(c).every((v) => shown.value.has(rowId(c, v)))
async function toggleAll(c: pods.ContainerEnv) {
  const rows = secretRows(c)
  if (allShown(c)) {
    rows.forEach((v) => shown.value.delete(rowId(c, v)))
    return
  }
  if (await fetchSecrets(rows.map((v) => v.sourceName))) rows.forEach((v) => shown.value.add(rowId(c, v)))
}
// A different object or cluster: forget what was revealed.
watch(() => [props.cluster, props.namespace, props.name], () => {
  secretData.value = {}
  shown.value = new Set()
})

const openSource = (v: pods.EnvRow) =>
  v.sourceName && emit('navigate', { kind: v.kind === 'secret' ? 'Secret' : 'ConfigMap', search: v.sourceName, namespace: props.namespace, open: true })

// KEY=value lines, for a local .env or a quick diff. Secrets only if revealed.
const copied = ref('')
async function copyEnv(c: pods.ContainerEnv) {
  const lines = c.vars
    .filter((v) => !v.overridden && (!v.secret || (shown.value.has(rowId(c, v)) && secretValue(v) !== undefined)))
    .map((v) => `${v.name}=${v.secret ? secretValue(v) : v.value}`)
  await ClipboardSetText(lines.join('\n'))
  copied.value = c.container
  window.setTimeout(() => copied.value === c.container && (copied.value = ''), 1500)
}
</script>

<template>
  <section v-if="error || containers.length" class="border-b border-zinc-800/70 px-4 py-3 text-xs">
    <div class="mb-2 flex items-center gap-2">
      <h3 class="text-xs font-semibold text-zinc-500">{{ tr('Environment') }}</h3>
      <span class="rounded-full bg-zinc-800 px-1.5 text-[0.625rem] text-zinc-400 tabular-nums">{{ total }}</span>
      <input
        v-if="total > 8" v-model="filter" spellcheck="false" :placeholder="tr('Filtrar variáveis…')"
        class="ml-auto h-6 w-40 rounded border border-zinc-800 bg-zinc-950 px-2 text-xs text-zinc-200 outline-none focus:border-sky-600"
      />
    </div>
    <p v-if="error" class="text-rose-400">{{ error }}</p>

    <div v-for="c in containers" :key="c.container" class="mb-3 last:mb-0">
      <div v-if="containers.length > 1 || c.init" class="mb-1 flex items-center gap-2">
        <span class="font-mono text-zinc-300">{{ c.container }}</span>
        <span v-if="c.init" class="rounded bg-zinc-800 px-1 text-[0.625rem] text-zinc-400">{{ tr('init') }}</span>
      </div>
      <p v-for="n in c.notes" :key="n" class="mb-1 text-amber-300/90">{{ n }}</p>
      <p v-if="secretErr" class="mb-1 text-rose-400">{{ secretErr }}</p>
      <ul class="divide-y divide-zinc-800/60 rounded border border-zinc-800/80">
        <li v-for="v in visible(c)" :key="v.name + v.source + v.overridden" class="flex items-start gap-2 px-2 py-1" :class="v.overridden && 'opacity-50'">
          <span class="w-2/5 shrink-0 break-all font-mono text-zinc-200 select-text" :class="v.overridden && 'line-through'">{{ v.name }}</span>
          <span class="min-w-0 flex-1 font-mono break-all">
            <template v-if="v.secret && !v.missing">
              <span v-if="shown.has(rowId(c, v))" class="text-zinc-300 select-text">{{ secretValue(v) ?? tr('(binário)') }}</span>
              <span v-else class="text-zinc-500">••••••</span>
              <button class="ml-2 text-[0.6875rem] text-sky-400 hover:underline" @click="toggleSecret(c, v)">{{ shown.has(rowId(c, v)) ? tr('ocultar') : tr('mostrar') }}</button>
            </template>
            <span v-else-if="v.missing" class="text-rose-400">{{ tr('(não existe)') }}</span>
            <span v-else-if="v.value === '' && (v.kind === 'field' || v.kind === 'resource')" class="text-zinc-500">{{ tr('(definido no pod)') }}</span>
            <span v-else class="text-zinc-400 select-text">{{ v.value }}</span>
            <span v-if="v.kind !== 'value'" class="block text-[0.6875rem]">
              <button v-if="v.sourceName" class="text-sky-400 hover:underline" :title="tr('Abrir {a}', { a: v.sourceName })" @click="openSource(v)">{{ v.source }}</button>
              <span v-else class="text-zinc-500">{{ v.source }}</span>
              <span v-if="v.fromEnv" class="text-zinc-600"> · envFrom</span>
              <span v-if="v.overridden" class="text-zinc-600"> · {{ tr('substituída') }}</span>
            </span>
          </span>
        </li>
        <li v-if="!visible(c).length" class="px-2 py-1 text-zinc-500">{{ tr('Nenhuma variável.') }}</li>
      </ul>
      <div class="mt-1 flex gap-3 text-[0.6875rem]">
        <button class="flex items-center gap-1 text-zinc-500 hover:text-zinc-200" :title="tr('Copia NOME=valor de cada variável (secrets só se estiverem à mostra)')" @click="copyEnv(c)">
          <Icon :name="copied === c.container ? 'check' : 'copy'" :size="11" />{{ copied === c.container ? tr('Copiado') : tr('Copiar como .env') }}
        </button>
        <button v-if="secretRows(c).length" class="text-zinc-500 hover:text-zinc-200" @click="toggleAll(c)">
          {{ allShown(c) ? tr('Ocultar secrets') : tr('Mostrar secrets') }}
        </button>
        <button v-if="c.vars.some((v) => v.overridden)" class="text-zinc-500 hover:text-zinc-200" @click="showOverridden = !showOverridden">
          {{ showOverridden ? tr('Esconder substituídas') : tr('Mostrar substituídas') }}
        </button>
      </div>
    </div>
  </section>
</template>
