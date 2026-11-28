<script setup lang="ts">
/**
 * "Copy as kubectl": the commands for this object, ready to paste. Useful to
 * learn kubectl or to repeat an action in a script or another terminal.
 */
import { computed, ref } from 'vue'
import type { resources } from '../../wailsjs/go/models'
import { ClipboardSetText } from '../../wailsjs/runtime/runtime'
import { isKind } from '@/lib/actions'
import { tr } from '@/lib/i18n'
import type { Row } from '@/lib/types'
import { useRancher } from '@/stores/rancher'
import { useClusters } from '@/stores/clusters'
import Icon from './Icon.vue'

const props = defineProps<{ cluster: string; kind: resources.Kind; row: Row }>()
const emit = defineEmits<{ close: []; terminal: [] }>()

const q = (s: string) => (/^[\w.@:/=+-]+$/.test(s) ? s : `'${s.replace(/'/g, `'\\''`)}'`)

// Rancher clusters exist only inside Leme (no kubeconfig entry), so --context
// would not work outside it; Leme's local terminal is already pointed at them.
const clusters = useClusters()
const fromRancher = computed(() => !!useRancher().serverOf(clusters.contexts.find((c) => c.name === props.cluster)?.source ?? ''))

const commands = computed(() => {
  const k = props.kind
  const ns = props.row.namespace
  const base = `kubectl${fromRancher.value ? '' : ` --context ${q(props.cluster)}`}${ns ? ` -n ${q(ns)}` : ''}`
  const ref = `${k.resource}${k.group ? `.${k.group}` : ''}/${props.row.name}`
  const out: [string, string][] = [
    [tr('Ver o YAML'), `${base} get ${ref} -o yaml`],
    [tr('Descrever (eventos e estado)'), `${base} describe ${ref}`],
  ]
  if (isKind(k, '', 'pods')) {
    out.push(
      [tr('Logs ao vivo'), `${base} logs -f ${props.row.name} --all-containers`],
      [tr('Logs da execução anterior'), `${base} logs ${props.row.name} --previous --all-containers`],
      [tr('Shell no container'), `${base} exec -it ${props.row.name} -- sh`],
      [tr('Reiniciar (excluir o pod)'), `${base} delete pod ${props.row.name}`],
    )
  }
  const workload = isKind(k, 'apps', 'deployments') || isKind(k, 'apps', 'statefulsets') || isKind(k, 'apps', 'daemonsets')
  if (workload) {
    out.push(
      [tr('Logs ao vivo'), `${base} logs -f ${ref} --all-containers`],
      [tr('Reiniciar (rollout)'), `${base} rollout restart ${ref}`],
      [tr('Acompanhar o rollout'), `${base} rollout status ${ref}`],
      [tr('Histórico de versões'), `${base} rollout history ${ref}`],
    )
    if (!isKind(k, 'apps', 'daemonsets')) out.push([tr('Escalar'), `${base} scale ${ref} --replicas=2`])
    if (isKind(k, 'apps', 'deployments')) out.push([tr('Voltar para a versão anterior'), `${base} rollout undo ${ref}`])
  }
  if (isKind(k, '', 'services')) out.push([tr('Port-forward'), `${base} port-forward ${ref} 8080:80`])
  if (isKind(k, '', 'nodes')) {
    out.push(
      [tr('Cordon'), `${base} cordon ${props.row.name}`],
      [tr('Drain'), `${base} drain ${props.row.name} --ignore-daemonsets --delete-emptydir-data`],
    )
  }
  return out
})

const copied = ref('')
async function copy(cmd: string) {
  await ClipboardSetText(cmd)
  copied.value = cmd
  window.setTimeout(() => copied.value === cmd && (copied.value = ''), 1500)
}
</script>

<template>
  <div class="fixed inset-0 z-50 grid place-items-center bg-black/60" @click.self="emit('close')" @keydown.esc="emit('close')">
    <div class="flex max-h-[86vh] w-[720px] max-w-[94vw] flex-col rounded-xl border border-zinc-800 bg-zinc-900 text-sm shadow-2xl">
      <div class="flex items-center gap-2 border-b border-zinc-800 px-4 py-3">
        <h2 class="min-w-0 truncate font-semibold text-zinc-100">{{ tr('Comandos kubectl') }} · {{ kind.kind }} {{ row.name }}</h2>
        <button class="ml-auto rounded px-2 py-1 text-xs text-zinc-400 hover:bg-zinc-800 hover:text-zinc-100" @click="emit('close')">{{ tr('Fechar') }}</button>
      </div>
      <ul class="min-h-0 divide-y divide-zinc-800 overflow-auto">
        <li v-for="[label, cmd] in commands" :key="cmd" class="flex items-center gap-3 px-4 py-2">
          <div class="min-w-0 flex-1">
            <div class="text-xs text-zinc-400">{{ label }}</div>
            <code class="block truncate font-mono text-xs text-zinc-100 select-text" :title="cmd">{{ cmd }}</code>
          </div>
          <button
            class="flex shrink-0 items-center gap-1 rounded border px-2 py-1 text-xs"
            :class="copied === cmd ? 'border-emerald-700 text-emerald-300' : 'border-zinc-700 text-zinc-300 hover:bg-zinc-800'"
            @click="copy(cmd)"
          ><Icon :name="copied === cmd ? 'check' : 'copy'" :size="12" />{{ copied === cmd ? tr('Copiado') : tr('Copiar') }}</button>
        </li>
      </ul>
      <p class="border-t border-zinc-800 px-4 py-2.5 text-xs text-zinc-500">
        <template v-if="fromRancher">{{ tr('Este cluster vem do Rancher: use os comandos no terminal local do Leme, que já aponta para ele.') }}</template>
        <template v-else>{{ tr('No terminal local do Leme o --context não é necessário: ele já aponta para este cluster.') }}</template>
        <button class="ml-1 text-sky-400 hover:underline" @click="emit('terminal'); emit('close')">{{ tr('Abrir terminal local') }}</button>
      </p>
    </div>
  </div>
</template>
