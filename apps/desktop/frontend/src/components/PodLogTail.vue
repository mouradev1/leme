<script setup lang="ts">
/**
 * The last lines of a container's log, right in the pod panel: often enough to
 * see the error without opening a log tab. Fetched once (no stream); refresh
 * on demand.
 */
import { nextTick, ref, watch } from 'vue'
import { TailLogs } from '../../wailsjs/go/api/ResourceAPI'
import { errMsg } from '@/lib/bridge'
import { tr } from '@/lib/i18n'
import Icon from './Icon.vue'

const props = defineProps<{ cluster: string; namespace: string; pod: string; containers: string[] }>()
const emit = defineEmits<{ open: [container: string] }>()

const LINES = 20
const container = ref(props.containers.at(-1) ?? '') // init containers come first, so the last one is a regular container
const lines = ref<string[]>([])
const loading = ref(false)
const error = ref('')
const box = ref<HTMLElement | null>(null)

const ERR = /\b(ERROR|ERR|FATAL|PANIC|CRITICAL|EXCEPTION|Traceback)\b|"level"\s*:\s*"(error|fatal)"/i
const WARN = /\b(WARN|WARNING)\b|"level"\s*:\s*"warn/i

async function load() {
  if (!container.value) return
  loading.value = true
  error.value = ''
  try {
    lines.value = await TailLogs(props.cluster, props.namespace, props.pod, container.value, LINES)
  } catch (e) {
    lines.value = []
    error.value = errMsg(e)
  } finally {
    loading.value = false
    await nextTick()
    if (box.value) box.value.scrollTop = box.value.scrollHeight
  }
}
watch(() => props.containers.join(','), () => {
  if (!props.containers.includes(container.value)) container.value = props.containers.at(-1) ?? ''
})
watch([() => props.pod, container], load, { immediate: true })
</script>

<template>
  <section class="border-b border-zinc-800/70 px-4 py-3 text-xs">
    <div class="mb-2 flex items-center gap-2">
      <h3 class="font-semibold text-zinc-500">{{ tr('Últimas linhas do log') }}</h3>
      <select v-if="containers.length > 1" v-model="container" class="rounded bg-zinc-900 px-1.5 py-0.5 text-zinc-200 outline-none">
        <option v-for="c in containers" :key="c" :value="c">{{ c }}</option>
      </select>
      <button class="ml-auto grid h-6 w-6 place-items-center rounded text-zinc-400 hover:bg-zinc-800 hover:text-zinc-100 disabled:opacity-50" :disabled="loading" :title="tr('Atualizar')" @click="load">
        <Icon name="refresh" :size="12" />
      </button>
      <button class="rounded border border-zinc-700 px-2 py-0.5 text-zinc-300 hover:bg-zinc-800" :title="tr('Abrir os logs ao vivo numa aba')" @click="emit('open', container)">{{ tr('Abrir logs') }}</button>
    </div>
    <p v-if="error" class="text-rose-400">{{ error }}</p>
    <div v-else ref="box" class="max-h-56 overflow-auto rounded border border-zinc-800 bg-zinc-950 py-1 font-mono text-[0.6875rem] leading-[1.0625rem] select-text">
      <div
        v-for="(l, i) in lines" :key="i" class="px-2 break-all whitespace-pre-wrap"
        :class="ERR.test(l) ? 'bg-rose-500/10 text-rose-200' : WARN.test(l) ? 'bg-amber-500/10 text-amber-100' : 'text-zinc-300'"
      >{{ l }}</div>
      <p v-if="!lines.length && !loading" class="px-2 py-1 text-zinc-500">{{ tr('Sem linhas de log.') }}</p>
    </div>
  </section>
</template>
