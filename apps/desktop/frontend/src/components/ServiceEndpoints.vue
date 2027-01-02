<script setup lang="ts">
/**
 * Where a Service sends traffic: its ports (port -> targetPort) and the pod
 * addresses behind it, ready first. An empty list with a selector usually
 * means the selector matches no ready pod.
 */
import { computed, ref, watch } from 'vue'
import { ServiceEndpoints } from '../../wailsjs/go/api/ResourceAPI'
import type { resources } from '../../wailsjs/go/models'
import { errMsg } from '@/lib/bridge'
import { openForward } from '@/lib/forward'
import { tr } from '@/lib/i18n'
import { usePolling } from '@/lib/visibility'
import type { NavigateTarget } from '@/lib/types'

const props = defineProps<{ cluster: string; namespace: string; name: string; rv: string }>()
const emit = defineEmits<{ navigate: [NavigateTarget] }>()

const data = ref<resources.ServiceEndpoints | null>(null)
const error = ref('')
async function load() {
  try {
    data.value = await ServiceEndpoints(props.cluster, props.namespace, props.name)
    error.value = ''
  } catch (e) {
    error.value = errMsg(e)
  }
}
// Endpoints change without the Service changing: reload on its updates and every 10s.
watch(() => [props.cluster, props.namespace, props.name, props.rv], load, { immediate: true })
usePolling(load, 10_000)

const ready = computed(() => data.value?.endpoints.filter((e) => e.ready).length ?? 0)
const selector = computed(() => Object.entries(data.value?.selector ?? {}).map(([k, v]) => `${k}=${v}`).join(','))
const openPod = (pod: string) => emit('navigate', { kind: 'Pod', search: pod, namespace: props.namespace, open: true })
</script>

<template>
  <section class="border-b border-zinc-800/70 px-4 py-3 text-xs">
    <div class="mb-2 flex items-center gap-2">
      <h3 class="text-xs font-semibold text-zinc-500">{{ tr('Endpoints') }}</h3>
      <span v-if="data" class="tabular-nums" :class="data.endpoints.length && ready === data.endpoints.length ? 'text-emerald-400' : ready ? 'text-amber-300' : 'text-rose-400'">
        {{ tr('{a} de {b} prontos', { a: ready, b: data.endpoints.length }) }}
      </span>
    </div>
    <p v-if="error" class="text-rose-400">{{ error }}</p>
    <template v-if="data">
      <div class="mb-2 space-y-0.5 font-mono text-[0.6875rem] text-zinc-400">
        <div>{{ data.type }}<template v-if="data.clusterIP && data.clusterIP !== 'None'"> · {{ data.clusterIP }}</template><template v-if="data.clusterIP === 'None'"> · headless</template></div>
        <div v-for="p in data.ports" :key="p.name + p.port + p.protocol" class="flex items-center gap-2">
          <span class="min-w-0 truncate">{{ p.name ? `${p.name}: ` : '' }}{{ p.port }} <span class="text-zinc-600">→</span> {{ p.targetPort }}/{{ p.protocol }}<template v-if="p.nodePort"> · nodePort {{ p.nodePort }}</template></span>
          <button
            v-if="p.protocol === 'TCP' && selector" class="ml-auto shrink-0 rounded border border-zinc-700 px-2 py-0.5 font-sans text-zinc-200 hover:bg-zinc-800"
            @click="openForward({ cluster, kind: 'service', namespace, name, port: p.port })"
          >{{ tr('Encaminhar') }}</button>
        </div>
        <div v-for="x in data.external" :key="x" class="select-text">{{ tr('externo') }}: {{ x }}</div>
      </div>

      <ul v-if="data.endpoints.length" class="divide-y divide-zinc-800/60 rounded border border-zinc-800/80">
        <li v-for="e in data.endpoints" :key="e.address" class="flex items-center gap-2 px-2 py-1">
          <span class="h-2 w-2 shrink-0 rounded-full" :class="e.ready ? 'bg-emerald-500' : e.terminating ? 'bg-zinc-500' : 'bg-amber-500'" :title="e.ready ? tr('pronto') : e.terminating ? tr('encerrando') : tr('não pronto')" />
          <span class="w-28 shrink-0 font-mono text-zinc-200 select-text">{{ e.address }}</span>
          <button v-if="e.pod" class="min-w-0 truncate text-sky-400 hover:underline" :title="e.pod" @click="openPod(e.pod)">{{ e.pod }}</button>
          <span class="ml-auto shrink-0 font-mono text-[0.6875rem] text-zinc-500">{{ e.ports.join(', ') }}</span>
        </li>
      </ul>
      <p v-else-if="data.type === 'ExternalName'" class="text-zinc-500">{{ tr('ExternalName: o DNS do service aponta para o nome externo, sem endpoints.') }}</p>
      <p v-else-if="selector" class="text-amber-300/90">
        {{ tr('Nenhum endpoint: nenhum pod pronto combina com o selector') }} <span class="font-mono select-text">{{ selector }}</span>.
        {{ tr('Confira os labels dos pods e a readiness probe.') }}
      </p>
      <p v-else class="text-zinc-500">{{ tr('Service sem selector: os endpoints são criados à mão (ou por outro controller).') }}</p>
    </template>
  </section>
</template>
