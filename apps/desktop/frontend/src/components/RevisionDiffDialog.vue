<script setup lang="ts">
/**
 * What changed between two revisions of a Deployment: their pod templates side
 * by side (older on the left), the same view as the YAML editor's Diff.
 */
import { onBeforeUnmount, onMounted, ref } from 'vue'
import type * as Monaco from 'monaco-editor/esm/vs/editor/editor.api'
import { RevisionTemplate } from '../../wailsjs/go/api/ResourceAPI'
import { errMsg } from '@/lib/bridge'
import { tr } from '@/lib/i18n'
import { loadMonaco } from '@/lib/monaco'
import { monacoTheme } from '@/lib/theme'
import { px } from '@/lib/zoom'
import Icon from './Icon.vue'

const props = defineProps<{ cluster: string; namespace: string; name: string; from: number; to: number }>()
const emit = defineEmits<{ close: [] }>()

const host = ref<HTMLElement | null>(null)
const error = ref('')
const same = ref(false)
let editor: Monaco.editor.IStandaloneDiffEditor | null = null
let models: Monaco.editor.ITextModel[] = []

onMounted(async () => {
  try {
    const [monaco, a, b] = await Promise.all([
      loadMonaco(),
      RevisionTemplate(props.cluster, props.namespace, props.name, props.from),
      RevisionTemplate(props.cluster, props.namespace, props.name, props.to),
    ])
    same.value = a === b
    models = [monaco.editor.createModel(a, 'yaml'), monaco.editor.createModel(b, 'yaml')]
    editor = monaco.editor.createDiffEditor(host.value!, {
      automaticLayout: true, readOnly: true, renderSideBySide: true, minimap: { enabled: false },
      fontSize: px(13), scrollBeyondLastLine: false, theme: monacoTheme(),
    })
    editor.setModel({ original: models[0], modified: models[1] })
  } catch (e) {
    error.value = errMsg(e)
  }
})
onBeforeUnmount(() => {
  editor?.dispose()
  models.forEach((m) => m.dispose())
})
</script>

<template>
  <div class="fixed inset-0 z-50 grid place-items-center bg-black/60 backdrop-blur-[2px]" @click.self="emit('close')" @keydown.esc="emit('close')">
    <div class="flex h-[80vh] w-[1100px] max-w-[94vw] flex-col rounded-xl border border-zinc-800 bg-zinc-900 text-sm shadow-2xl">
      <div class="flex items-center gap-2 border-b border-zinc-800 px-4 py-3">
        <h2 class="min-w-0 flex-1 truncate font-semibold text-zinc-100">
          {{ tr('Comparar revisões') }} · {{ name }}
          <span class="ml-2 font-mono text-xs font-normal text-zinc-400">r{{ from }} → r{{ to }}</span>
        </h2>
        <span v-if="same" class="text-xs text-zinc-500">{{ tr('sem diferenças no modelo dos pods') }}</span>
        <button class="grid h-7 w-7 place-items-center rounded-md text-zinc-400 hover:bg-zinc-800 hover:text-zinc-100" :title="tr('Fechar')" @click="emit('close')"><Icon name="close" :size="14" /></button>
      </div>
      <p v-if="error" class="px-4 py-3 text-xs text-rose-400">{{ error }}</p>
      <div ref="host" class="min-h-0 flex-1" />
    </div>
  </div>
</template>
