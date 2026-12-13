<script setup lang="ts">
/**
 * Copy files between this computer and a container (like `kubectl cp`):
 * download a file or folder, or send local files into a folder. Needs tar in
 * the container. Sending is hidden on read-only clusters and asks for the
 * cluster name on production ones.
 */
import { computed, inject, onMounted, ref } from 'vue'
import { DownloadFromPod, PodContainers, UploadToPod } from '../../wailsjs/go/api/ResourceAPI'
import { errMsg } from '@/lib/bridge'
import { confirmKey } from '@/lib/confirm'
import { bytes } from '@/lib/format'
import { isProd, isReadOnly } from '@/lib/guard'
import { tr } from '@/lib/i18n'
import Icon from './Icon.vue'

const props = defineProps<{ cluster: string; namespace: string; pod: string; container?: string }>()
const emit = defineEmits<{ close: [] }>()
const confirm = inject(confirmKey)

const containers = ref<string[]>([])
const container = ref(props.container ?? '')
const remotePath = ref('/tmp')
const busy = ref<'' | 'down' | 'up'>('')
const msg = ref<{ ok: boolean; text: string } | null>(null)

onMounted(async () => {
  try {
    containers.value = (await PodContainers(props.cluster, props.namespace, props.pod)).containers ?? []
    if (!container.value || !containers.value.includes(container.value)) container.value = containers.value[0] ?? ''
  } catch (e) {
    msg.value = { ok: false, text: errMsg(e) }
  }
})

const target = computed(() => ({ namespace: props.namespace, pod: props.pod, container: container.value }))
const valid = computed(() => !!container.value && remotePath.value.trim().startsWith('/'))
const summary = (files: number, size: number) => tr('{n} arquivo(s), {b}', { n: files, b: bytes(size) })

async function download() {
  busy.value = 'down'
  msg.value = null
  try {
    const r = await DownloadFromPod(props.cluster, target.value, remotePath.value.trim())
    if (r.path) msg.value = { ok: true, text: tr('Copiado para {p} ({s})', { p: r.path, s: summary(r.files, r.bytes) }) }
  } catch (e) {
    msg.value = { ok: false, text: errMsg(e) }
  } finally {
    busy.value = ''
  }
}

async function sendNow() {
  busy.value = 'up'
  msg.value = null
  try {
    const r = await UploadToPod(props.cluster, target.value, remotePath.value.trim())
    if (r.path) msg.value = { ok: true, text: tr('Enviado para {p} no container ({s})', { p: r.path, s: summary(r.files, r.bytes) }) }
  } catch (e) {
    msg.value = { ok: false, text: errMsg(e) }
  } finally {
    busy.value = ''
  }
}
function upload() {
  if (isProd(props.cluster) && confirm) {
    confirm(tr('Enviar arquivos para {a} no pod {b}? Arquivos com o mesmo nome são substituídos.', { a: remotePath.value.trim(), b: props.pod }), sendNow, true)
  } else void sendNow()
}
</script>

<template>
  <div class="fixed inset-0 z-50 grid place-items-center bg-black/60 backdrop-blur-[2px]" @click.self="!busy && emit('close')" @keydown.esc="!busy && emit('close')">
    <div class="w-[480px] max-w-[92vw] rounded-xl border border-zinc-800 bg-zinc-900 text-sm shadow-2xl">
      <div class="flex items-center gap-2 border-b border-zinc-800 px-5 py-3">
        <Icon name="folder" :size="16" class="text-sky-300" />
        <h2 class="min-w-0 flex-1 truncate font-semibold text-zinc-100">{{ tr('Copiar arquivos') }} · {{ pod }}</h2>
        <button class="grid h-7 w-7 place-items-center rounded-md text-zinc-400 hover:bg-zinc-800 hover:text-zinc-100" :title="tr('Fechar')" :disabled="!!busy" @click="emit('close')"><Icon name="close" :size="14" /></button>
      </div>

      <div class="space-y-4 px-5 py-4 text-xs">
        <label v-if="containers.length > 1" class="block">
          <span class="mb-1.5 block text-zinc-400">{{ tr('Container') }}</span>
          <select v-model="container" class="h-8 w-full rounded-md border border-zinc-800 bg-zinc-950 px-2 text-zinc-200 outline-none focus:border-sky-600">
            <option v-for="c in containers" :key="c" :value="c">{{ c }}</option>
          </select>
        </label>

        <label class="block">
          <span class="mb-1.5 block text-zinc-400">{{ tr('Caminho no container') }}</span>
          <input
            v-model="remotePath" spellcheck="false" :placeholder="tr('/caminho/arquivo-ou-pasta')"
            class="h-8 w-full rounded-md border border-zinc-800 bg-zinc-950 px-2 font-mono text-zinc-200 outline-none focus:border-sky-600"
          />
          <span class="mt-1 block text-zinc-500">{{ tr('Baixar: o arquivo ou a pasta (com o conteúdo) nesse caminho. Enviar: a pasta de destino, que precisa existir.') }}</span>
        </label>

        <p class="text-zinc-500">{{ tr('O container precisa ter o comando tar, como no kubectl cp. Links simbólicos não são copiados.') }}</p>

        <p v-if="msg" class="rounded-md border px-3 py-2 break-all" :class="msg.ok ? 'border-emerald-900/60 bg-emerald-950/30 text-emerald-300' : 'border-rose-900/60 bg-rose-950/40 text-rose-300'">{{ msg.text }}</p>
      </div>

      <div class="flex justify-end gap-2 border-t border-zinc-800 px-5 py-3">
        <button
          v-if="!isReadOnly(cluster)"
          class="flex items-center gap-1.5 rounded-md border border-zinc-700 px-3 py-1.5 text-xs text-zinc-200 hover:bg-zinc-800 disabled:opacity-50"
          :disabled="!valid || !!busy" @click="upload"
        ><Icon name="upload" :size="13" />{{ busy === 'up' ? tr('Enviando…') : tr('Enviar arquivos…') }}</button>
        <button
          class="flex items-center gap-1.5 rounded-md bg-sky-600 px-3 py-1.5 text-xs font-medium text-white hover:bg-sky-500 disabled:opacity-50"
          :disabled="!valid || !!busy" @click="download"
        ><Icon name="download" :size="13" />{{ busy === 'down' ? tr('Baixando…') : tr('Baixar…') }}</button>
      </div>
    </div>
  </div>
</template>
