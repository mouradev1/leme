<script setup lang="ts">
import { tr } from '@/lib/i18n'
import { isProd, isReadOnly } from '@/lib/guard'
import { px, zoom } from '@/lib/zoom'
/**
 * YAML editor with server-side validation and diff.
 *
 *  Diff  -> Apply(dryRun) returns the object exactly as the API server would
 *           persist it (defaults, webhooks, strict field validation) and shows
 *           it against the live version in Monaco's DiffEditor.
 *  Apply -> edit semantics (like `kubectl edit`): what's in the editor is
 *           what gets saved, including removed fields. resourceVersion in the
 *           buffer is an optimistic lock: a stale buffer fails, never silently
 *           overwrites. Warns when a deploy tool also manages the object.
 */
import { onBeforeUnmount, onMounted, ref, shallowRef, watch } from 'vue'
import type * as Monaco from 'monaco-editor/esm/vs/editor/editor.api'
import { Apply, GetYAML } from '../../wailsjs/go/api/ResourceAPI'
import type { resources } from '../../wailsjs/go/models'
import { loadMonaco, type MonacoApi } from '@/lib/monaco'
import { monacoTheme } from '@/lib/theme'
import { errMsg } from '@/lib/bridge'
import Icon from './Icon.vue'
import { render, TEMPLATES, type Template } from '@/lib/templates'

const props = defineProps<{
  cluster: string
  kind?: resources.Ref // omit (with initialYaml) to create a new resource
  namespace?: string
  name?: string
  initialYaml?: string
  kindName?: string // e.g. "Pod", shown in the toolbar
}>()
const emit = defineEmits<{ close: []; applied: [yaml: string, warnings: string]; dirty: [dirty: boolean]; template: [kind: string] }>()

const host = ref<HTMLElement | null>(null)
const mode = ref<'edit' | 'diff'>('edit')
const busy = ref(false)
const showKeys = ref(false)
const dirty = ref(false) // buffer differs from what was last loaded/applied
const confirmClose = ref(false)
watch(dirty, (d) => emit('dirty', d))
watch(zoom, () => {
  common.fontSize = px(13)
  editor.value?.updateOptions({ fontSize: px(13) })
  diff.value?.updateOptions({ fontSize: px(13) })
}) // the dock asks before closing a tab with unapplied changes

function requestClose() {
  if (dirty.value) confirmClose.value = true
  else emit('close')
}
const message = ref<{ kind: 'ok' | 'err' | 'warn'; text: string } | null>(null)

let monaco: MonacoApi
const editor = shallowRef<Monaco.editor.IStandaloneCodeEditor | null>(null)
const diff = shallowRef<Monaco.editor.IStandaloneDiffEditor | null>(null)
let model: Monaco.editor.ITextModel
let live = '' // last version fetched from the cluster

const KEYS: [string, string][] = [
  ['⌘F', tr('Buscar')],
  ['⌥⌘F', tr('Buscar e substituir')],
  ['⌘G / ⇧⌘G', tr('Próxima / anterior')],
  ['⌘D', tr('Adicionar próxima ocorrência ao cursor')],
  ['⇧⌘L', tr('Selecionar todas as ocorrências')],
  ['⌥ + clique', 'Cursor extra'],
  ['⌥⇧ + arrastar', tr('Seleção em coluna')],
  ['⌘/', 'Comentar / descomentar linha'],
  ['⌥↑ / ⌥↓', 'Mover linha'],
  ['⇧⌥↓', 'Duplicar linha'],
  ['⇧⌘K', 'Apagar linha'],
  ['⌥⌘[ / ⌥⌘]', 'Recolher / expandir bloco'],
  ['⌘S', tr('Aplicar no cluster')],
]

const common: Monaco.editor.IEditorOptions = {
  automaticLayout: true, // ResizeObserver-based; the drawer is resizable
  minimap: { enabled: false },
  fontSize: px(13),
  scrollBeyondLastLine: false,
  renderWhitespace: 'boundary',
  folding: true,
  showFoldingControls: 'mouseover',
  find: { addExtraSpaceOnTop: false, seedSearchStringFromSelection: 'selection', autoFindInSelection: 'multiline' },
}

// The editor the user is typing in (the modified side when diffing).
function active(): Monaco.editor.ICodeEditor | null {
  return editor.value ?? diff.value?.getModifiedEditor() ?? null
}
function run(actionId: string) {
  const ed = active()
  if (!ed) return
  ed.focus()
  void ed.getAction(actionId)?.run()
}

async function fetchLive() {
  if (!props.kind || !props.name) return props.initialYaml ?? ''
  return GetYAML(props.cluster, props.kind, props.namespace ?? '', props.name)
}

onMounted(async () => {
  monaco = await loadMonaco()
  live = await fetchLive().catch((e) => {
    message.value = { kind: 'err', text: errMsg(e) }
    return ''
  })
  if (!props.name) {
    const ns = /^ {2}namespace: *(\S+)/m.exec(live)?.[1] ?? 'default'
    picked.value = TEMPLATES.find((x) => render(x, ns) === live)?.id ?? ''
  }
  model = monaco.editor.createModel(live, 'yaml')
  model.updateOptions({ tabSize: 2, insertSpaces: true })
  model.onDidChangeContent(() => {
    dirty.value = model.getValue() !== live
    if (!dirty.value) confirmClose.value = false
  })
  showEditor()
})

function disposeViews() {
  editor.value?.dispose()
  diff.value?.dispose()
  editor.value = diff.value = null
}

function showEditor() {
  disposeViews()
  mode.value = 'edit'
  editor.value = monaco.editor.create(host.value!, { ...common, model, theme: monacoTheme() })
  editor.value.addCommand(monaco.KeyMod.CtrlCmd | monaco.KeyCode.KeyS, () => void apply())
}

async function showDiff() {
  busy.value = true
  message.value = null
  try {
    const { yaml: result, warnings } = await Apply(props.cluster, model.getValue(), { dryRun: true })
    disposeViews()
    mode.value = 'diff'
    const d = monaco.editor.createDiffEditor(host.value!, {
      ...common, theme: monacoTheme(), readOnly: true, renderSideBySide: true,
    })
    d.setModel({
      original: monaco.editor.createModel(live, 'yaml'),
      modified: monaco.editor.createModel(result, 'yaml'),
    })
    diff.value = d
    message.value = warnings?.length
      ? { kind: 'warn', text: tr('Dry-run OK: à direita está exatamente o que o servidor gravaria.\n{a}', { a: warnings.join('\n') }) }
      : { kind: 'ok', text: tr('Dry-run OK: à direita está exatamente o que o servidor gravaria.') }
  } catch (e) {
    message.value = { kind: 'err', text: errMsg(e) }
  } finally {
    busy.value = false
  }
}

// Production: the first Apply arms, a second one within 4s applies.
const armed = ref(false)
const armedClose = ref(false) // the armed click was "Apply and close"
let armTimer = 0
async function apply(closeAfter = false) {
  if (isReadOnly(props.cluster)) {
    message.value = { kind: 'err', text: tr('Cluster em modo somente leitura: use Diff para validar sem aplicar.') }
    return
  }
  if (isProd(props.cluster) && !armed.value) {
    armed.value = true
    armedClose.value = closeAfter
    clearTimeout(armTimer)
    armTimer = window.setTimeout(() => (armed.value = false), 4000)
    return
  }
  closeAfter = closeAfter || armedClose.value
  armed.value = false
  armedClose.value = false
  busy.value = true
  message.value = null
  try {
    const { yaml: result, warnings } = await Apply(props.cluster, model.getValue(), { dryRun: false })
    live = result
    model.setValue(result) // fresh resourceVersion for the next save
    if (mode.value === 'diff') showEditor()
    message.value = warnings?.length
      ? { kind: 'warn', text: tr('Aplicado.') + '\n' + warnings.join('\n') }
      : { kind: 'ok', text: tr('Aplicado.') }
    // Closing takes the message bar with it: the warnings go along to the app.
    emit('applied', result, closeAfter ? (warnings ?? []).join('\n') : '')
    if (closeAfter) emit('close')
  } catch (e) {
    message.value = { kind: 'err', text: errMsg(e) }
  } finally {
    busy.value = false
  }
}

// New resource: start from an example. Typed changes are never dropped unasked.
const picked = ref('')
const pending = ref<Template | null>(null)
function pick(e: Event) {
  const select = e.target as HTMLSelectElement
  const x = TEMPLATES.find((t) => t.id === select.value)
  select.value = picked.value // stays on the old one until the example is in
  if (!x) return
  if (dirty.value) pending.value = x
  else useTemplate(x)
}
function useTemplate(x: Template) {
  const ns = /^ {2}namespace: *(\S+)/m.exec(model.getValue())?.[1] ?? 'default'
  pending.value = null
  picked.value = x.id
  live = render(x, ns)
  model.setValue(live)
  dirty.value = false
  message.value = null
  if (mode.value === 'diff') showEditor()
  emit('template', x.kind)
}

async function reload() {
  live = await fetchLive()
  model.setValue(live)
  if (mode.value === 'diff') showEditor()
}

onBeforeUnmount(() => {
  if (diff.value) {
    const m = diff.value.getModel()
    m?.original.dispose()
    m?.modified.dispose()
  }
  disposeViews()
  model?.dispose()
})
</script>

<template>
  <div class="flex h-full flex-col bg-zinc-950">
    <!-- One toolbar: what is being edited, editor tools, then the actions -->
    <div class="flex min-h-10 shrink-0 flex-wrap items-center gap-1.5 border-b border-zinc-800 px-3 py-1 text-xs whitespace-nowrap">
      <label v-if="!name" class="chip">
        <span class="text-zinc-500">{{ tr('Modelo') }}</span>
        <select :value="picked" class="max-w-56 cursor-pointer bg-zinc-900 outline-none" :disabled="busy" @change="pick">
          <option value="" disabled>{{ kindName || tr('Escolher') }}</option>
          <option v-for="t in TEMPLATES" :key="t.id" :value="t.id">{{ tr(t.label) }}</option>
        </select>
      </label>
      <span v-else-if="kindName" class="chip"><span class="text-zinc-500">{{ tr('Tipo') }}</span>{{ kindName }}</span>
      <span v-if="name" class="chip max-w-80" :title="name"><span class="text-zinc-500">{{ tr('Nome') }}</span><span class="truncate">{{ name }}</span></span>
      <span v-if="namespace" class="chip"><span class="text-zinc-500">Namespace</span>{{ namespace }}</span>

      <span class="mx-1 h-4 w-px shrink-0 bg-zinc-800" />
      <button class="tool" :title="tr('Buscar (⌘F)')" @click="run('actions.find')"><Icon name="search" :size="15" /></button>
      <button class="tool" :title="tr('Buscar e substituir (⌥⌘F)')" @click="run('editor.action.startFindReplaceAction')"><Icon name="replace" :size="15" /></button>
      <button class="tool" :title="tr('Editar todas as ocorrências da seleção de uma vez (⇧⌘L)')" @click="run('editor.action.selectHighlights')"><Icon name="cursors" :size="15" /></button>
      <div class="relative">
        <button class="tool" :class="showKeys && 'bg-zinc-800 text-zinc-100'" :title="tr('Atalhos do editor')" @click="showKeys = !showKeys"><Icon name="help" :size="15" /></button>
        <div v-if="showKeys" class="fixed z-50 mt-1 w-72 rounded-lg border border-zinc-800 bg-zinc-900 p-3 text-[0.6875rem] text-zinc-300 shadow-2xl shadow-black/60" @mouseleave="showKeys = false">
          <div v-for="[k, d] in KEYS" :key="k" class="flex justify-between gap-3 py-0.5">
            <span class="text-zinc-400">{{ d }}</span><kbd class="font-mono text-zinc-200">{{ k }}</kbd>
          </div>
        </div>
      </div>
      <button class="tool" :title="tr('Recarregar do cluster (descarta alterações)')" :disabled="busy" @click="reload"><Icon name="refresh" :size="15" /></button>
      <div class="ml-1 flex shrink-0 rounded-md border border-zinc-800 p-0.5">
        <button class="seg" :class="mode === 'edit' && 'seg-on'" :disabled="busy" @click="mode !== 'edit' && showEditor()">{{ tr('Editar') }}</button>
        <button class="seg" :class="mode === 'diff' && 'seg-on'" :disabled="busy" :title="tr('Comparar com o que o servidor gravaria (dry-run)')" @click="mode !== 'diff' && showDiff()">{{ tr('Diff') }}</button>
      </div>

      <!-- Actions stay together and drop to a second row when narrow -->
      <div class="ml-auto flex shrink-0 items-center gap-1.5">
      <span v-if="dirty" class="flex shrink-0 items-center gap-1.5 text-[0.6875rem] text-amber-300">
        <span class="h-1.5 w-1.5 rounded-full bg-amber-400" /> {{ tr('não salvo') }}
      </span>
      <button class="shrink-0 rounded-md px-2.5 py-1 text-zinc-300 hover:bg-zinc-800 hover:text-zinc-100" @click="requestClose">{{ tr('Cancelar') }}</button>
      <span v-if="isReadOnly(cluster)" class="shrink-0 rounded-md border border-zinc-700 px-2 py-1 text-zinc-400">{{ tr('somente leitura') }}</span>
      <template v-else>
        <button
          class="shrink-0 rounded-md border px-2.5 py-1 font-medium disabled:opacity-50"
          :class="armed && !armedClose ? 'border-rose-600 bg-rose-600 text-white' : isProd(cluster) ? 'border-rose-700/70 text-rose-200 hover:bg-rose-950' : 'border-zinc-700 text-zinc-100 hover:bg-zinc-800'"
          :disabled="busy" :title="isProd(cluster) ? tr('Cluster de produção: clique duas vezes para aplicar (⌘S)') : tr('Aplicar no cluster (⌘S)')" @click="apply()"
        >{{ armed && !armedClose ? tr('Confirmar em produção') : tr('Aplicar') }}</button>
        <button
          class="shrink-0 rounded-md px-3 py-1 font-medium text-white disabled:opacity-50"
          :class="armed && armedClose ? 'bg-rose-600 hover:bg-rose-500' : isProd(cluster) ? 'bg-rose-700/80 hover:bg-rose-600' : 'bg-sky-600 hover:bg-sky-500'"
          :disabled="busy" :title="tr('Aplica e fecha a aba')" @click="apply(true)"
        >{{ armed && armedClose ? tr('Confirmar em produção') : tr('Aplicar e fechar') }}</button>
      </template>
      </div>
    </div>

    <div v-if="pending" class="flex flex-wrap items-center gap-3 border-b border-amber-900/60 bg-amber-950/40 px-4 py-2 text-xs text-amber-200">
      {{ tr('Trocar pelo modelo "{a}"? O que você escreveu será substituído.', { a: tr(pending.label) }) }}
      <button class="ml-auto rounded-md px-2.5 py-1 text-zinc-300 hover:bg-zinc-800" @click="pending = null">{{ tr('Cancelar') }}</button>
      <button class="rounded-md bg-sky-600 px-2.5 py-1 font-medium text-white hover:bg-sky-500" @click="useTemplate(pending)">{{ tr('Substituir') }}</button>
    </div>

    <!-- Unsaved-changes guard -->
    <div v-if="confirmClose" class="flex items-center gap-3 border-b border-amber-900/60 bg-amber-950/40 px-4 py-2 text-xs text-amber-200">
      {{ tr('Há alterações não aplicadas.') }}
      <button class="ml-auto rounded-md border border-amber-800 px-2 py-0.5 hover:bg-amber-900/40" @click="emit('close')">{{ tr('Descartar e fechar') }}</button>
      <button class="rounded-md px-2 py-0.5 text-zinc-300 hover:bg-zinc-800" @click="confirmClose = false">{{ tr('Continuar editando') }}</button>
    </div>
    <div
      v-if="message"
      class="whitespace-pre-wrap px-3 py-1.5 text-xs"
      :class="message.kind === 'err' ? 'bg-rose-950 text-rose-300' : message.kind === 'warn' ? 'bg-amber-950/60 text-amber-200' : 'bg-emerald-950 text-emerald-300'"
    >{{ message.text }}</div>
    <div ref="host" class="min-h-0 flex-1" />
  </div>
</template>

<style scoped>
@reference "../style.css";
.chip { @apply flex shrink-0 items-center gap-1.5 rounded border border-zinc-800 bg-zinc-900 px-2 py-0.5 text-zinc-200; }
.tool { @apply grid h-7 w-7 shrink-0 place-items-center rounded-md text-zinc-400 hover:bg-zinc-800 hover:text-zinc-100 disabled:opacity-40; }
.seg { @apply rounded px-2.5 py-0.5 text-zinc-400 hover:text-zinc-100 disabled:opacity-40; }
.seg-on { @apply bg-zinc-800 text-zinc-100; }
</style>
