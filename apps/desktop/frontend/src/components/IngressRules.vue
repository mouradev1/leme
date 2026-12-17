<script setup lang="ts">
/**
 * An Ingress as host + path rows: each host opens in the browser (https when
 * spec.tls lists it) and each backend leads to its Service.
 */
import { computed, ref, watch } from 'vue'
import { IngressRules } from '../../wailsjs/go/api/ResourceAPI'
import type { resources } from '../../wailsjs/go/models'
import { BrowserOpenURL } from '../../wailsjs/runtime/runtime'
import { errMsg } from '@/lib/bridge'
import { tr } from '@/lib/i18n'
import { hostURL } from '@/lib/ingress'
import type { NavigateTarget } from '@/lib/types'

const props = defineProps<{ cluster: string; namespace: string; name: string; rv: string }>()
const emit = defineEmits<{ navigate: [NavigateTarget] }>()

const data = ref<resources.IngressRules | null>(null)
const error = ref('')
watch(() => [props.cluster, props.namespace, props.name, props.rv], async () => {
  try {
    data.value = await IngressRules(props.cluster, props.namespace, props.name)
    error.value = ''
  } catch (e) {
    error.value = errMsg(e)
  }
}, { immediate: true })

const rules = computed(() => (data.value?.rules ?? []).map((r) => ({ ...r, url: hostURL(r.host, r.path, r.tls) })))
const openService = (name: string) => emit('navigate', { kind: 'Service', search: name, namespace: props.namespace, open: true })
const openSecret = (name: string) => emit('navigate', { kind: 'Secret', search: name, namespace: props.namespace, open: true })
</script>

<template>
  <section class="border-b border-zinc-800/70 px-4 py-3 text-xs">
    <div class="mb-2 flex items-center gap-2">
      <h3 class="text-xs font-semibold text-zinc-500">{{ tr('Regras') }}</h3>
      <span v-if="data?.addresses.length" class="ml-auto font-mono text-[0.6875rem] text-zinc-500 select-text">{{ data.addresses.join(', ') }}</span>
    </div>
    <p v-if="error" class="text-rose-400">{{ error }}</p>
    <template v-if="data">
      <ul v-if="rules.length" class="divide-y divide-zinc-800/60 rounded border border-zinc-800/80">
        <li v-for="(r, i) in rules" :key="i" class="px-2 py-1.5">
          <div class="flex min-w-0 items-center gap-1.5">
            <span v-if="r.tls" class="shrink-0 rounded bg-emerald-500/15 px-1 text-[0.625rem] text-emerald-300" :title="tr('Host com TLS (https)')">TLS</span>
            <button
              v-if="r.url" class="min-w-0 truncate text-left font-mono text-sky-400 hover:underline"
              :title="tr('Abrir {a} no navegador', { a: r.url })" @click="BrowserOpenURL(r.url)"
            >{{ r.host }}<span class="text-sky-300/70">{{ r.path }}</span></button>
            <span v-else class="min-w-0 truncate font-mono text-zinc-300 select-text" :title="r.host ? undefined : tr('Qualquer host')">
              {{ r.host || '*' }}<span class="text-zinc-500">{{ r.path }}</span>
            </span>
            <span v-if="r.pathType" class="shrink-0 text-[0.625rem] text-zinc-600">{{ r.pathType }}</span>
          </div>
          <div class="mt-0.5 flex items-center gap-1 pl-0.5 font-mono text-[0.6875rem] text-zinc-500">
            <span class="text-zinc-600">→</span>
            <button v-if="r.backend.service" class="text-sky-400/90 hover:underline" :title="tr('Abrir o service {a}', { a: r.backend.service })" @click="openService(r.backend.service)">{{ r.backend.service }}</button>
            <span v-if="r.backend.service && r.backend.port">:{{ r.backend.port }}</span>
            <span v-if="r.backend.resource" class="select-text">{{ r.backend.resource }}</span>
          </div>
        </li>
      </ul>
      <p v-else class="text-zinc-500">{{ tr('Sem regras de host/path.') }}</p>

      <div v-if="data.defaultBackend?.service || data.defaultBackend?.resource" class="mt-2 text-zinc-500">
        {{ tr('Backend padrão') }}:
        <button v-if="data.defaultBackend.service" class="font-mono text-sky-400/90 hover:underline" @click="openService(data.defaultBackend.service)">{{ data.defaultBackend.service }}</button><span v-if="data.defaultBackend.port" class="font-mono">:{{ data.defaultBackend.port }}</span>
        <span v-if="data.defaultBackend.resource" class="font-mono">{{ data.defaultBackend.resource }}</span>
      </div>
      <div v-for="t in data.tls" :key="t.secret + t.hosts.join()" class="mt-1 text-zinc-500">
        TLS: <span class="font-mono text-zinc-400 select-text">{{ (t.hosts ?? []).join(', ') || tr('todos os hosts') }}</span>
        <template v-if="t.secret"> · <button class="font-mono text-sky-400/90 hover:underline" @click="openSecret(t.secret)">{{ t.secret }}</button></template>
      </div>
    </template>
  </section>
</template>
