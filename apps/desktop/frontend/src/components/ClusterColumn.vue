<script setup lang="ts">
/**
 * One cluster's part of the main area. Side by side, its header says which
 * cluster it is (color and name, red for production), and confirmations asked
 * inside it are always about this cluster, never the neighbour.
 */
import { tr } from '@/lib/i18n'
import { inject, provide } from 'vue'
import { confirmKey } from '@/lib/confirm'
import { clusterBg, clusterInitials, clusterLabel, isProd, isReadOnly } from '@/lib/guard'
import { useClusters } from '@/stores/clusters'
import Icon from './Icon.vue'

const props = defineProps<{ cluster: string; dual: boolean; focused: boolean; maximized?: boolean }>()
const emit = defineEmits<{ focus: []; close: []; menu: [e: MouseEvent] }>()
const store = useClusters()

const confirm = inject(confirmKey)!
provide(confirmKey, (title, run, danger) => {
  emit('focus')
  confirm(title, run, danger)
})
</script>

<template>
  <div class="relative flex min-w-0 flex-col" :class="dual && 'dual'" :style="dual ? { '--cluster': clusterBg(cluster) } : undefined" @mousedown.capture="emit('focus')" @focusin="emit('focus')">
    <header
      v-if="dual" class="flex h-9 shrink-0 items-center gap-2 border-t-2 px-2.5 text-xs"
      :class="isProd(cluster)
        ? focused ? 'border-rose-500 bg-rose-700 text-rose-50' : 'border-rose-900 bg-rose-950 text-rose-300'
        : focused ? 'border-sky-500 bg-sky-600 text-white' : 'border-sky-800 bg-zinc-925 text-zinc-500'"
      @contextmenu.prevent="emit('menu', $event)"
    >
      <span class="grid h-5 w-5 shrink-0 place-items-center rounded text-[0.5625rem] font-bold text-white ring-1 ring-white/40" :style="{ background: clusterBg(cluster) }">{{ clusterInitials(cluster) }}</span>
      <span class="min-w-0 truncate font-semibold" :title="cluster">{{ clusterLabel(cluster) }}</span>
      <span v-if="isProd(cluster)" class="shrink-0 font-semibold">{{ tr('Produção') }}</span>
      <span v-if="isReadOnly(cluster)" class="shrink-0 opacity-75">{{ tr('somente leitura') }}</span>
      <span class="min-w-0 truncate opacity-60">{{ store.sessions[cluster]?.server?.version }}</span>
      <button
        class="ml-auto grid h-6 w-6 shrink-0 place-items-center rounded-md opacity-70 hover:bg-black/20 hover:opacity-100"
        :title="tr('Tirar este cluster do lado a lado (continua conectado)')" @click.stop="emit('close')"
      ><Icon name="close" :size="12" /></button>
    </header>
    <div v-show="!maximized" class="flex min-h-0 flex-1">
      <slot />
    </div>
    <slot name="dock" />
    <!-- Side by side: a frame around the column the keyboard and sidebar act on -->
    <div v-if="dual && focused" class="pointer-events-none absolute inset-0 z-40 border-2" :class="isProd(cluster) ? 'border-rose-500' : 'border-sky-500'" />
  </div>
</template>
