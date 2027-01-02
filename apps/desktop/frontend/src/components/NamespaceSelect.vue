<script setup lang="ts">
/** Multi-select namespace filter with type-ahead. [] means all namespaces. */
import { tr } from '@/lib/i18n'
import { computed, nextTick, ref } from 'vue'
import { useDismiss } from '@/lib/dom'
import Icon from './Icon.vue'

const props = defineProps<{ options: string[]; disabled?: boolean; projects?: Record<string, string> }>()
const model = defineModel<string[]>({ required: true })
const emit = defineEmits<{ open: [] }>()

const open = ref(false)
const q = ref('')
const root = ref<HTMLElement | null>(null)
const input = ref<HTMLInputElement | null>(null)
useDismiss(root, () => (open.value = false))

const label = computed(() => {
  if (props.disabled) return 'Cluster-wide'
  const v = model.value
  if (!v.length) return tr('Todos os namespaces')
  if (v.length <= 2) return v.join(', ')
  return `${v.length} namespaces`
})

const filtered = computed(() => {
  const s = q.value.trim().toLowerCase()
  // A selected namespace that is gone stays listed, so it can be un-ticked.
  const all = [...new Set([...props.options, ...model.value])].sort()
  const list = s ? all.filter((o) => o.toLowerCase().includes(s)) : all
  // Selected first, so they're easy to un-tick in long lists.
  const sel = new Set(model.value)
  return [...list.filter((o) => sel.has(o)), ...list.filter((o) => !sel.has(o))]
})

// Rancher clusters: namespaces grouped by Project (how teams think of them).
const groups = computed(() => {
  const p = props.projects ?? {}
  if (!Object.keys(p).length) return null
  const m = new Map<string, string[]>()
  for (const ns of filtered.value) {
    const g = p[ns] ?? tr('Sem projeto')
    if (!m.has(g)) m.set(g, [])
    m.get(g)!.push(ns)
  }
  return [...m].sort(([a], [b]) => (a === 'Sem projeto' ? 1 : b === 'Sem projeto' ? -1 : a.localeCompare(b)))
})
function selectProject(list: string[]) {
  model.value = [...list].sort()
  open.value = false
}

async function toggleOpen() {
  if (props.disabled) return
  open.value = !open.value
  if (open.value) emit('open')
  q.value = ''
  await nextTick()
  input.value?.focus()
}

function toggle(ns: string) {
  const set = new Set(model.value)
  if (set.has(ns)) set.delete(ns)
  else set.add(ns)
  model.value = [...set].sort()
}

function only(ns: string) {
  model.value = [ns]
  open.value = false
}

function onEnter() {
  const first = filtered.value[0]
  if (first) only(first)
}
</script>

<template>
  <div ref="root" class="relative">
    <button
      class="flex h-8 w-56 items-center gap-2 rounded-md border border-zinc-800 bg-zinc-900 px-2.5 text-left text-xs hover:border-zinc-700 disabled:cursor-not-allowed disabled:opacity-50"
      :disabled="disabled" @click="toggleOpen"
    >
      <svg class="h-3.5 w-3.5 shrink-0 text-zinc-500" viewBox="0 0 16 16" fill="none" stroke="currentColor" stroke-width="1.5">
        <path d="M2 4.5h4l1.5 1.5H14v6.5H2z" />
      </svg>
      <span class="min-w-0 flex-1 truncate" :class="model.length ? 'text-sky-300' : 'text-zinc-300'">{{ label }}</span>
      <svg class="h-3 w-3 shrink-0 text-zinc-500" viewBox="0 0 12 12" fill="currentColor"><path d="M3 4.5 6 7.5 9 4.5z" /></svg>
    </button>

    <div v-if="open" class="absolute top-9 left-0 z-40 w-72 overflow-hidden rounded-lg border border-zinc-800 bg-zinc-900 shadow-2xl shadow-black/50">
      <div class="border-b border-zinc-800 p-2">
        <input
          ref="input" v-model="q" :placeholder="tr('Filtrar namespaces…')"
          class="w-full rounded bg-zinc-950 px-2 py-1.5 text-xs outline-none placeholder:text-zinc-600"
          @keydown.enter.prevent="onEnter"
        />
      </div>
      <div class="max-h-80 overflow-auto py-1 text-xs">
        <button
          class="flex w-full items-center gap-2 px-3 py-1.5 hover:bg-zinc-800"
          :class="!model.length && 'text-sky-300'" @click="model = []; open = false"
        >
          <span class="grid w-3.5 place-items-center"><Icon v-if="!model.length" name="check" :size="13" /></span> {{ tr('Todos os namespaces') }}
        </button>
        <div class="my-1 border-t border-zinc-800" />
        <template v-for="[g, list] in groups ?? [['', filtered]]" :key="g">
        <div v-if="g" class="group/p flex items-center gap-2 px-3 pt-2 pb-1 text-xs font-semibold text-zinc-500">
          <span class="min-w-0 flex-1 truncate" :title="tr('Projeto do Rancher: {a}', { a: g })">{{ g }}</span>
          <button class="hidden rounded px-1.5 font-normal tracking-normal normal-case text-zinc-400 group-hover/p:block hover:bg-zinc-700 hover:text-zinc-100" @click="selectProject(list)">{{ tr('selecionar projeto') }}</button>
        </div>
        <div
          v-for="ns in list" :key="ns"
          class="group flex cursor-pointer items-center gap-2 px-3 py-1.5 hover:bg-zinc-800"
          @click="toggle(ns)"
        >
          <span
            class="grid h-3.5 w-3.5 place-items-center rounded-sm border text-[0.625rem]"
            :class="model.includes(ns) ? 'border-sky-500 bg-sky-500 text-white' : 'border-zinc-600'"
          ><Icon v-if="model.includes(ns)" name="check" :size="11" /></span>
          <span class="min-w-0 flex-1 truncate">{{ ns }}</span>
          <button class="hidden rounded px-1.5 text-[0.625rem] text-zinc-400 group-hover:block hover:bg-zinc-700 hover:text-zinc-100" @click.stop="only(ns)">
            {{ tr('somente') }}
          </button>
        </div>
        </template>
        <p v-if="!filtered.length" class="px-3 py-2 text-zinc-500">{{ tr('Nenhum namespace') }}</p>
      </div>
    </div>
  </div>
</template>
