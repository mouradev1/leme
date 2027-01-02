<script setup lang="ts">
import { canCreate, rowActions } from '@/lib/access'
import { tr } from '@/lib/i18n'
import { isReadOnly } from '@/lib/guard'
import { addRecent } from '@/lib/recents'
import { findProblems } from '@/lib/problems'
import { px, zoom } from '@/lib/zoom'
import { kindRank, pluralKind, sortKinds } from '@/lib/kinds'
/**
 * Generic, virtualized resource list for ANY kind (built-in or CRD).
 * Columns come from the API server's Table printer (same as `kubectl get`);
 * we enrich them client-side: live metrics, owner links, container squares,
 * status colors, live age. Only visible rows hit the DOM.
 */
import { computed, h, nextTick, onBeforeUnmount, onMounted, ref, toRef, watch } from 'vue'
import {
  FlexRender, getCoreRowModel, getSortedRowModel, useVueTable,
  type ColumnDef, type RowSelectionState, type SortingFn, type SortingState, type VisibilityState,
} from '@tanstack/vue-table'
import { useVirtualizer } from '@tanstack/vue-virtual'
import { ClipboardSetText } from '../../wailsjs/runtime/runtime'
import type { resources } from '../../wailsjs/go/models'
import { useResourceWatch } from '@/composables/useResourceWatch'
import { useMetrics } from '@/composables/useMetrics'
import { useColumnWidths } from '@/composables/useColumnWidths'
import { useNow } from '@/composables/useNow'
import { hostsOf, hostURL } from '@/lib/ingress'
import { BrowserOpenURL } from '../../wailsjs/runtime/runtime'
import { useClusters } from '@/stores/clusters'
import type { Column, NavigateTarget, Row, RowAction, ContainerAction } from '@/lib/types'
import { age, bytes, cell as fmt, cpu } from '@/lib/format'
import { makeMatcher } from '@/lib/search'
import { STATUS_COLUMNS, statusTone, toneClass } from '@/lib/status'
import { actionLabel, dangerous, isKind } from '@/lib/actions'
import NamespaceSelect from './NamespaceSelect.vue'
import Icon from './Icon.vue'
import SearchBox from './SearchBox.vue'
import ContextMenu, { type MenuItem } from './ContextMenu.vue'
import DetailsDrawer from './DetailsDrawer.vue'
import PeekDrawer from './PeekDrawer.vue'

const props = withDefaults(defineProps<{ cluster: string; kind: resources.Kind; focus?: string; focused?: boolean }>(), { focused: true })
const emit = defineEmits<{
  action: [action: RowAction, row: Row, kind: resources.Kind]
  bulkDelete: [rows: Row[]]
  navigate: [target: NavigateTarget]
  create: []
  container: [action: ContainerAction, container: string, row: Row]
  focusDone: []
}>()
const search = defineModel<string>('search', { default: '' })

const store = useClusters()
const session = computed(() => store.sessions[props.cluster])
const namespaces = computed(() => session.value?.namespaces ?? [])
const selectedNamespaces = computed({
  get: () => session.value?.selectedNamespaces ?? [],
  set: (v: string[]) => store.setNamespaces(props.cluster, v),
})
const caseSensitive = ref(false)
const regex = ref(false)

const isPods = computed(() => isKind(props.kind, '', 'pods'))
const isIngresses = computed(() => isKind(props.kind, 'networking.k8s.io', 'ingresses'))
const isNodes = computed(() => isKind(props.kind, '', 'nodes'))

// One namespace -> server-side filter. Several -> watch all, filter here.
const nsFilter = computed(() => (props.kind.namespaced ? selectedNamespaces.value : []))
const queryNs = computed(() => (nsFilter.value.length === 1 ? nsFilter.value[0] : ''))
const query = computed<resources.Query>(() => ({ namespace: queryNs.value, labelSelector: '', fieldSelector: '' }))
const { columns, rows, loading, error } = useResourceWatch(toRef(props, 'cluster'), toRef(props, 'kind'), query)

const metricsScope = computed<'pods' | 'nodes' | null>(() => (isPods.value ? 'pods' : isNodes.value ? 'nodes' : null))
const { usage, available: metricsOk } = useMetrics(toRef(props, 'cluster'), metricsScope, queryNs)
const usageOf = (r: Row) => usage.value.get(`${r.namespace ?? ''}/${r.name}`)

// Youngest row, recomputed only when rows change (not on every tick).
const youngest = computed(() => {
  let y = 0
  for (const r of rows.value) {
    const t = r.created ? Date.parse(r.created) : 0
    if (t > y) y = t
  }
  return y
})
const now = useNow(() => youngest.value)

// ---- filtering -------------------------------------------------------------
const matcher = computed(() => makeMatcher(search.value, caseSensitive.value, regex.value))

// Pods: one-click filters for what usually matters in an incident (same rules
// as "Problems now" on the overview). Events: only warnings.
type Quick = '' | 'problems' | 'restarted' | 'pending' | 'warnings'
const quick = ref<Quick>('')
watch(() => props.kind.resource, () => (quick.value = ''))
const isEvents = computed(() => props.kind.resource === 'events' && (props.kind.group === '' || props.kind.group === 'events.k8s.io'))
const quickSets = computed<Partial<Record<Exclude<Quick, ''>, Set<string>>> | null>(() => {
  const cols = columns.value
  if (isEvents.value) {
    const iType = cols.findIndex((c) => c.name.toLowerCase() === 'type')
    if (iType < 0) return null
    return { warnings: new Set(rows.value.filter((r) => fmt(r.cells[iType]) === 'Warning').map((r) => r.uid)) }
  }
  if (!isPods.value) return null
  const iStatus = cols.findIndex((c) => c.name.toLowerCase() === 'status')
  const iRestarts = cols.findIndex((c) => c.name.toLowerCase() === 'restarts')
  const problems = new Set(findProblems(cols, rows.value).map((p) => p.uid))
  const restarted = new Set<string>()
  const pending = new Set<string>()
  for (const r of rows.value) {
    if ((Number.parseInt(fmt(r.cells[iRestarts]), 10) || 0) > 0) restarted.add(r.uid)
    if (/^Pending$|ContainerCreating|PodInitializing|^Init:/.test(fmt(r.cells[iStatus]))) pending.add(r.uid)
  }
  return { problems, restarted, pending }
})
const QUICK_LABELS: [Exclude<Quick, ''>, string][] = [['problems', 'Com problema'], ['restarted', 'Reiniciaram'], ['pending', 'Pendentes'], ['warnings', 'Só warnings']]
const QUICK = computed(() => QUICK_LABELS.filter(([q]) => quickSets.value?.[q]))

// Kind tabs: the other common kinds of this section (Workloads, Config, Network...).
const SKIP_SECTIONS = new Set(['Custom Resources', 'Other', 'Events', 'Namespaces', 'Nodes'])
const kindTabs = computed(() => {
  const sec = store.sectionsOf(props.cluster).find((s) => s.kinds.some((k) => k.group === props.kind.group && k.resource === props.kind.resource))
  if (!sec || SKIP_SECTIONS.has(sec.name)) return []
  const list = sortKinds(sec.kinds).filter((k) => kindRank(k) < 999).slice(0, 12)
  return list.length > 1 ? list : []
})

const filtered = computed(() => {
  let list = rows.value
  const qs = quickSets.value
  const set = quick.value ? qs?.[quick.value] : undefined
  if (set) list = list.filter((r) => set.has(r.uid))
  if (nsFilter.value.length > 1) {
    const set = new Set(nsFilter.value)
    list = list.filter((r) => set.has(r.namespace ?? ''))
  }
  const m = matcher.value
  return m && !m.error ? list.filter(m.test) : list
})

// ---- columns ---------------------------------------------------------------
const statusIdx = computed(() => columns.value.findIndex((c) => STATUS_COLUMNS.has(c.name)))
const hasOwners = computed(() => rows.value.some((r) => r.owner))

const asNum = (v: unknown): number | null =>
  typeof v === 'number' ? v : typeof v === 'string' && /^-?\d/.test(v) ? parseFloat(v) : null
const smartSort: SortingFn<Row> = (a, b, id) => {
  const x = a.getValue(id), y = b.getValue(id)
  const nx = asNum(x), ny = asNum(y)
  if (nx !== null && ny !== null) return nx - ny
  return fmt(x).localeCompare(fmt(y), undefined, { numeric: true })
}

const link = (text: string, go: () => void, title = text) =>
  h('button', {
    class: 'max-w-full truncate text-left text-sky-400/90 hover:text-sky-300 hover:underline', title,
    onClick: (e: MouseEvent) => { e.stopPropagation(); go() },
  }, text)

function checkbox(checked: boolean, indeterminate: boolean, onChange: (e: unknown) => void) {
  return h('input', {
    type: 'checkbox', checked, indeterminate, class: 'h-3.5 w-3.5 cursor-pointer accent-sky-500',
    onClick: (e: MouseEvent) => e.stopPropagation(), onChange,
  })
}

/** "2/3" ready -> ■■□ like a container status strip. */
function readySquares(v: string, status: string) {
  const m = /^(\d+)\/(\d+)$/.exec(v)
  if (!m) return v
  const ready = +m[1], total = +m[2]
  const done = /Succeeded|Completed/.test(status)
  return h('div', { class: 'flex gap-[3px]', title: `${ready}/${total} containers prontos` },
    Array.from({ length: Math.min(total, 12) }, (_, i) =>
      h('span', { class: `h-2.5 w-2.5 rounded-[3px] ${done ? 'bg-zinc-600' : i < ready ? 'bg-emerald-500' : 'bg-amber-500/80'}` })))
}

function serverCol(c: Column, i: number): ColumnDef<Row, unknown> {
  const id = `c:${c.name}`
  const accessorFn = (r: Row) => r.cells[i] ?? ''
  if (isPods.value && c.name === 'Ready') {
    return { id, header: 'Containers', accessorFn, sortingFn: smartSort,
      cell: ({ row }) => readySquares(fmt(row.original.cells[i]), fmt(row.original.cells[statusIdx.value])) }
  }
  if (STATUS_COLUMNS.has(c.name)) {
    return { id, header: c.name, accessorFn, sortingFn: smartSort,
      cell: ({ getValue }) => { const v = fmt(getValue()); return h('span', { class: toneClass[statusTone(v)] }, v) } }
  }
  if (c.name === 'Restarts') {
    return { id, header: c.name, accessorFn, sortingFn: smartSort,
      cell: ({ getValue }) => { const v = fmt(getValue()); return h('span', { class: /^0\b/.test(v) || !v ? 'text-zinc-500' : 'text-amber-400' }, v) } }
  }
  if (isPods.value && c.name === 'Node') {
    return { id, header: c.name, accessorFn, sortingFn: smartSort,
      cell: ({ getValue }) => { const v = fmt(getValue()); return v && v !== '<none>' ? link(v, () => openPeek({ kind: 'Node', search: v }), tr('Ver detalhes do node {a}', { a: v })) : '' } }
  }
  if (isIngresses.value && c.name === 'Hosts') {
    // Each host opens in the browser; https when the Ingress serves 443.
    const iPorts = columns.value.findIndex((x) => x.name === 'Ports')
    return { id, header: c.name, accessorFn, sortingFn: smartSort,
      cell: ({ row }) => {
        const tls = iPorts >= 0 && /\b443\b/.test(fmt(row.original.cells[iPorts]))
        const hosts = hostsOf(fmt(row.original.cells[i]))
        if (!hosts.length) return fmt(row.original.cells[i])
        return h('span', { class: 'flex min-w-0 gap-x-2 truncate' }, hosts.map((host) => {
          const url = hostURL(host, '/', tls)
          return url ? link(host, () => BrowserOpenURL(url), tr('Abrir {a} no navegador', { a: url })) : h('span', host)
        }))
      } }
  }
  return { id, header: c.name, accessorFn, sortingFn: smartSort, cell: ({ getValue }) => fmt(getValue()) }
}

const columnDefs = computed<ColumnDef<Row, unknown>[]>(() => {
  const d: ColumnDef<Row, unknown>[] = [
    {
      id: 'select', enableSorting: false, enableHiding: false,
      header: ({ table }) => checkbox(table.getIsAllRowsSelected(), table.getIsSomeRowsSelected(), table.getToggleAllRowsSelectedHandler()),
      cell: ({ row }) => checkbox(row.getIsSelected(), false, row.getToggleSelectedHandler()),
    },
    { id: 'name', header: 'Name', enableHiding: false, accessorFn: (r) => r.name, sortingFn: 'alphanumeric',
      cell: ({ row }) => h('span', { class: 'text-zinc-100', title: row.original.name }, row.original.name) },
  ]
  if (props.kind.namespaced) {
    d.push({ id: 'namespace', header: 'Namespace', accessorFn: (r) => r.namespace ?? '',
      cell: ({ row }) => link(row.original.namespace ?? '', () => (selectedNamespaces.value = [row.original.namespace!]), tr('Filtrar por este namespace')) })
  }
  if (metricsScope.value && metricsOk.value) {
    d.push(
      { id: 'cpu', header: 'CPU', sortDescFirst: true, accessorFn: (r) => usageOf(r)?.cpu ?? -1,
        cell: ({ getValue }) => { const v = getValue() as number; return v < 0 ? h('span', { class: 'text-zinc-600' }, '—') : cpu(v) } },
      { id: 'memory', header: 'Memory', sortDescFirst: true, accessorFn: (r) => usageOf(r)?.memory ?? -1,
        cell: ({ getValue }) => { const v = getValue() as number; return v < 0 ? h('span', { class: 'text-zinc-600' }, '—') : bytes(v) } },
    )
  }
  columns.value.forEach((c, i) => {
    if (i > 0 && c.name !== 'Age') d.push(serverCol(c, i))
  })
  if (hasOwners.value) {
    d.push({ id: 'owner', header: 'Controlled By', accessorFn: (r) => (r.owner ? `${r.owner.kind}/${r.owner.name}` : ''),
      cell: ({ row }) => {
        const o = row.original.owner
        return o ? link(o.kind, () => openPeek({ kind: o.kind, search: o.name, namespace: row.original.namespace }), tr('Ver detalhes de {a}/{b}', { a: o.kind, b: o.name })) : ''
      } })
  }
  d.push(
    // -created: ascending sort = youngest first, like "smallest age".
    { id: 'age', header: 'Age', accessorFn: (r) => (r.created ? -Date.parse(r.created) : 0),
      cell: ({ getValue }) => age(-(getValue() as number), now.value) },
    { id: 'menu', enableSorting: false, enableHiding: false,
      header: () => h('button', {
        class: 'grid h-6 w-6 place-items-center rounded text-zinc-400 hover:bg-zinc-800 hover:text-zinc-100', title: tr('Colunas'),
        onClick: (e: MouseEvent) => { e.stopPropagation(); colMenu.value = { x: e.clientX - 200, y: e.clientY + 8 } },
      }, '⋮'),
      cell: ({ row }) => h('button', {
        class: 'grid h-6 w-6 place-items-center rounded text-zinc-500 hover:bg-zinc-800 hover:text-zinc-100',
        onClick: (e: MouseEvent) => { e.stopPropagation(); openMenu(e, row.original) },
      }, '⋮') },
  )
  return d
})

// ---- column visibility (persisted per kind) ---------------------------------
const narrow = ref(false)
const colKey = `leme:cols:${props.kind.group}/${props.kind.resource}`
const overrides = ref<VisibilityState>((() => {
  try { return JSON.parse(localStorage.getItem(colKey) ?? '{}') } catch { return {} }
})())
const visibility = computed<VisibilityState>(() => {
  const v: VisibilityState = {}
  for (const c of columns.value) {
    // "wide" columns hidden by default, except Node on pods (too useful).
    if (c.priority > 0 && !(isPods.value && c.name === 'Node')) v[`c:${c.name}`] = false
  }
  if (narrow.value) Object.assign(v, { cpu: false, memory: false })
  return { ...v, ...overrides.value }
})
const colMenu = ref<{ x: number; y: number } | null>(null)

// ---- table -----------------------------------------------------------------
const sorting = ref<SortingState>([{ id: 'name', desc: false }])
const rowSelection = ref<RowSelectionState>({})
const table = useVueTable({
  get data() { return filtered.value },
  get columns() { return columnDefs.value },
  state: {
    get sorting() { return sorting.value },
    get columnVisibility() { return visibility.value },
    get rowSelection() { return rowSelection.value },
  },
  onSortingChange: (u) => (sorting.value = typeof u === 'function' ? u(sorting.value) : u),
  onRowSelectionChange: (u) => (rowSelection.value = typeof u === 'function' ? u(rowSelection.value) : u),
  onColumnVisibilityChange: (u) => {
    overrides.value = typeof u === 'function' ? u(visibility.value) : u
    try { localStorage.setItem(colKey, JSON.stringify(overrides.value)) } catch { /* ignore */ }
  },
  enableRowSelection: true,
  getRowId: (r) => r.uid,
  getCoreRowModel: getCoreRowModel(),
  getSortedRowModel: getSortedRowModel(),
})
const selectedRows = computed(() => table.getSelectedRowModel().rows.map((r) => r.original))
const tableRows = computed(() => table.getRowModel().rows)

// ---- layout ----------------------------------------------------------------
const rowH = computed(() => px(34))
const WIDTHS: Record<string, [string, number]> = {
  select: ['40px', 40], name: ['minmax(240px,3fr)', 240], namespace: ['minmax(120px,1fr)', 120],
  cpu: ['76px', 76], memory: ['86px', 86], 'c:Ready': ['100px', 100], 'c:Restarts': ['90px', 90],
  owner: ['minmax(110px,1fr)', 110], age: ['70px', 70], menu: ['44px', 44],
}
// A narrow list (half of the window side by side) keeps status on screen:
// tighter name and namespace, and no usage columns unless asked for.
const NARROW: Record<string, [string, number]> = {
  name: ['minmax(180px,3fr)', 180], namespace: ['minmax(90px,1fr)', 90], 'c:Ready': ['86px', 86], 'c:Restarts': ['76px', 76], 'c:Status': ['132px', 132],
}
let sizes: ResizeObserver | null = null
onMounted(() => {
  if (!scrollEl.value) return
  sizes = new ResizeObserver(([e]) => (narrow.value = e.contentRect.width < px(760)))
  sizes.observe(scrollEl.value)
})
onBeforeUnmount(() => sizes?.disconnect())
const scalePx = (t: string) => t.replace(/(\d+)px/g, (_, n) => `${px(Number(n))}px`)
// Widths set by dragging a header's right edge (per kind); the rest stay automatic.
const colWidths = useColumnWidths(`${props.kind.group}/${props.kind.resource}`)
const FIXED = new Set(['select', 'menu'])
const tracks = computed(() => table.getVisibleLeafColumns().map((c) => {
  const set = colWidths.widths.value[c.id]
  if (set && !FIXED.has(c.id)) return [`${px(set)}px`, px(set)] as [string, number]
  const [css, w] = (narrow.value ? NARROW[c.id] : undefined) ?? WIDTHS[c.id] ?? ['minmax(100px,1fr)', 100]
  return [scalePx(css), px(w)] as [string, number]
}))
const gridStyle = computed(() => ({ display: 'grid', gridTemplateColumns: tracks.value.map((t) => t[0]).join(' ') }))
const minWidth = computed(() => `${tracks.value.reduce((s, t) => s + t[1], 0)}px`)

const scrollEl = ref<HTMLElement | null>(null)
const virtualizer = useVirtualizer(computed(() => ({
  count: tableRows.value.length,
  getScrollElement: () => scrollEl.value,
  estimateSize: () => rowH.value,
  overscan: 12,
})))

watch(zoom, () => nextTick(() => virtualizer.value.measure())) // rows changed height

// ---- details & menus ---------------------------------------------------------
const selectedUid = ref('')
const snapshot = ref<Row | null>(null)
const liveSelected = computed(() => (selectedUid.value ? rows.value.find((r) => r.uid === selectedUid.value) ?? null : null))
watch(liveSelected, (r) => r && (snapshot.value = r))
watch(() => liveSelected.value?.uid, () => {
  const r = liveSelected.value
  if (r) addRecent(props.cluster, { kind: props.kind.kind, name: r.name, namespace: r.namespace ?? '' })
})

// Open one object's details when asked (palette, problems list, recents).
watch([() => props.focus, rows], () => {
  if (!props.focus) return
  const r = rows.value.find((x) => `${x.namespace ?? ''}/${x.name}` === props.focus)
  if (!r) return
  peek.value = null
  selectedUid.value = r.uid
  snapshot.value = r
  emit('focusDone')
})
const detailsRow = computed(() => liveSelected.value ?? (selectedUid.value ? snapshot.value : null))

// Peek: details of a linked object (a pod's node, its owner, a volume's
// ConfigMap...) shown in the side panel without leaving this list.
const peek = ref<{ kind: resources.Kind; name: string; namespace?: string } | null>(null)
function openPeek(t: NavigateTarget) {
  const k = store.findKind(t.kind, props.cluster)
  if (!k || !t.search) return emit('navigate', t) // unknown kind: fall back to the list view
  peek.value = { kind: k, name: t.search, namespace: t.namespace }
}
function openPeekInList() {
  const p = peek.value
  if (!p) return
  peek.value = null
  selectedUid.value = ''
  emit('navigate', { kind: p.kind.kind, search: p.name, namespace: p.namespace })
}

function select(r: Row) {
  peek.value = null
  selectedUid.value = selectedUid.value === r.uid ? '' : r.uid
  snapshot.value = r
}

const menu = ref<{ x: number; y: number; row: Row } | null>(null)
function openMenu(e: MouseEvent, row: Row) {
  menu.value = { x: e.clientX, y: e.clientY, row }
}
const menuItems = computed<MenuItem<RowAction>[]>(() => {
  if (!menu.value) return []
  return (['details', ...rowActions(props.cluster, props.kind, menu.value.row)] as RowAction[]).map((a) => ({
    value: a, label: tr(actionLabel[a]), danger: dangerous.has(a), separatorBefore: a === 'delete',
  }))
})

function onAction(a: RowAction, row: Row) {
  if (a === 'details') return select(row)
  if (a === 'copy') return void ClipboardSetText(row.name)
  emit('action', a, row, props.kind)
}

function bulkDelete() {
  emit('bulkDelete', selectedRows.value)
  rowSelection.value = {}
}

// Keyboard (only in the focused pane, never while typing):
// up/down or j/k move the selection, / searches, l s e f run actions, Delete deletes.
const searchBox = ref<{ focus: () => void } | null>(null)
const KEY_ACTION: Record<string, RowAction> = { l: 'logs', s: 'shell', e: 'edit', f: 'portforward', r: 'restartpod', Delete: 'delete', Backspace: 'delete' }
function move(step: number) {
  const list = tableRows.value
  if (!list.length) return
  const i = list.findIndex((r) => r.original.uid === selectedUid.value)
  const next = list[Math.min(list.length - 1, Math.max(0, i < 0 ? 0 : i + step))]
  peek.value = null
  selectedUid.value = next.original.uid
  snapshot.value = next.original
  virtualizer.value.scrollToIndex(list.indexOf(next), { align: 'auto' })
}
function onKey(e: KeyboardEvent) {
  if (!props.focused || menu.value || colMenu.value) return
  const typing = (e.target as HTMLElement)?.closest('input,textarea,select,.monaco-editor,.xterm')
  if (typing || e.metaKey || e.ctrlKey || e.altKey) return
  if (e.key === 'Escape') {
    if (peek.value) peek.value = null
    else selectedUid.value = ''
    return
  }
  if (e.key === 'ArrowDown' || e.key === 'j') { e.preventDefault(); return move(1) }
  if (e.key === 'ArrowUp' || e.key === 'k') { e.preventDefault(); return move(-1) }
  if (e.key === '/') { e.preventDefault(); return searchBox.value?.focus() }
  const a = KEY_ACTION[e.key]
  const row = liveSelected.value
  if (!a || !row) return
  if (!rowActions(props.cluster, props.kind, row).includes(a)) return
  e.preventDefault()
  onAction(a, row)
}
onMounted(() => window.addEventListener('keydown', onKey))

// A click on the empty part of the list (below the rows) closes the side panel,
// like Esc. Rows, the header, buttons and the scrollbars keep their own clicks.
function onBlankClick(e: MouseEvent) {
  const el = e.target as HTMLElement
  if (el.closest('[data-row],[data-header],button,a,input')) return
  const box = scrollEl.value
  if (box && el === box && (e.offsetX >= box.clientWidth || e.offsetY >= box.clientHeight)) return // scrollbar
  if (window.getSelection()?.toString()) return // finishing a text selection
  peek.value = null
  selectedUid.value = ''
}
onBeforeUnmount(() => window.removeEventListener('keydown', onKey))
</script>

<template>
  <div class="relative flex h-full min-w-0">
    <div class="flex min-w-0 flex-1 flex-col">
      <!-- Kind tabs -->
      <nav v-if="kindTabs.length" class="flex h-9 shrink-0 items-end gap-1 overflow-x-auto overflow-y-hidden border-b border-zinc-800 px-3 text-[0.8125rem] whitespace-nowrap">
        <button
          v-for="k in kindTabs" :key="`${k.group}/${k.resource}`"
          class="-mb-px border-b-2 px-2.5 pb-1.5"
          :class="k.group === kind.group && k.resource === kind.resource ? 'border-sky-500 text-zinc-100' : 'border-transparent text-zinc-400 hover:text-zinc-100'"
          @click="emit('navigate', { kind: k.kind })"
        >{{ pluralKind(k.kind) }}</button>
      </nav>

      <!-- Toolbar -->
      <div class="flex flex-wrap items-center gap-2 border-b border-zinc-800/80 px-4 py-2.5">
        <h1 class="text-[0.9375rem] font-semibold text-zinc-100">{{ kind.kind }}</h1>
        <span class="rounded-full bg-zinc-800 px-2 py-0.5 text-[0.6875rem] text-zinc-400 tabular-nums">
          {{ filtered.length }}<template v-if="filtered.length !== rows.length"> / {{ rows.length }}</template>
        </span>
        <span v-if="loading" class="h-3 w-3 animate-spin rounded-full border-2 border-zinc-600 border-t-sky-400" :title="tr('Carregando…')" />
        <div v-if="quickSets" class="flex items-center gap-1">
          <button
            v-for="[q, l] in QUICK" :key="q"
            class="rounded border px-2 py-0.5 text-xs tabular-nums"
            :class="quick === q ? 'border-sky-600 bg-sky-500/15 text-sky-200' : 'border-zinc-800 text-zinc-400 hover:border-zinc-600 hover:text-zinc-200'"
            :title="isEvents ? tr('Mostrar só eventos do tipo Warning (clique de novo para ver todos)') : tr('Mostrar só estes pods (clique de novo para ver todos)')" @click="quick = quick === q ? '' : q"
          >{{ tr(l) }} <span :class="!quickSets[q]?.size ? 'text-zinc-500' : q === 'problems' ? 'text-rose-300' : q === 'warnings' ? 'text-amber-300' : 'text-zinc-500'">{{ quickSets[q]?.size ?? 0 }}</span></button>
        </div>
        <span v-if="metricsScope && !metricsOk" class="text-[0.6875rem] text-zinc-600" :title="tr('metrics-server não encontrado no cluster')">{{ tr('sem métricas') }}</span>
        <div class="ml-auto flex min-w-[300px] flex-1 flex-wrap items-center justify-end gap-2">
          <NamespaceSelect v-model="selectedNamespaces" :options="namespaces" :projects="session?.projects" @open="store.refreshNamespaces(cluster)" :disabled="!kind.namespaced" />
          <div class="flex max-w-md min-w-44 flex-1">
            <SearchBox
              ref="searchBox" :shortcut="focused"
              v-model="search" v-model:case-sensitive="caseSensitive" v-model:regex="regex"
              :placeholder="tr('Buscar {k}…', { k: kind.kind })" :error="matcher?.error"
            />
          </div>
          <button
            v-if="kind.verbs.includes('create') && !isReadOnly(cluster) && canCreate(cluster, kind, queryNs)"
            class="flex h-8 shrink-0 items-center gap-1.5 rounded-md bg-sky-600 px-3 text-xs font-medium text-white hover:bg-sky-500"
            :title="tr('Criar {k}', { k: kind.kind })" @click="emit('create')"
          ><Icon name="plus" :size="13" /> {{ tr('Criar') }}</button>
        </div>
      </div>

      <!-- Bulk actions -->
      <div v-if="selectedRows.length" class="flex items-center gap-3 border-b border-sky-900/50 bg-sky-950/30 px-4 py-1.5 text-xs">
        <span class="text-sky-200">{{ tr('{n} selecionado(s)', { n: selectedRows.length }) }}</span>
        <button v-if="kind.verbs.includes('delete')" class="rounded border border-rose-900 px-2 py-0.5 text-rose-300 hover:bg-rose-950" @click="bulkDelete">{{ tr('Excluir') }}</button>
        <button class="text-zinc-400 hover:text-zinc-200" @click="rowSelection = {}">{{ tr('Limpar seleção') }}</button>
      </div>
      <div v-if="error" class="border-b border-rose-900/50 bg-rose-950/40 px-4 py-1.5 text-xs text-rose-300">{{ error }}</div>

      <!-- Grid -->
      <div ref="scrollEl" class="min-h-0 flex-1 overflow-auto text-[0.8125rem]" @click="onBlankClick">
        <div :style="{ minWidth }">
          <div
            v-for="hg in table.getHeaderGroups()" :key="hg.id" :style="gridStyle" data-header
            class="sticky top-0 z-10 h-9 items-center border-b border-zinc-800 bg-zinc-925/95 text-[0.6875rem] font-medium text-zinc-400 backdrop-blur"
          >
            <div
              v-for="header in hg.headers" :key="header.id"
              class="relative flex h-full items-center gap-1 truncate px-3 select-none"
              :class="header.column.getCanSort() && 'cursor-pointer hover:text-zinc-100'"
              @click="header.column.getCanSort() && header.column.toggleSorting()"
            >
              <FlexRender :render="header.column.columnDef.header" :props="header.getContext()" />
              <span v-if="header.column.getIsSorted()" class="text-sky-400">{{ header.column.getIsSorted() === 'asc' ? '↑' : '↓' }}</span>
              <span
                v-if="!FIXED.has(header.id)"
                class="absolute inset-y-1.5 right-0 w-1.5 cursor-col-resize border-r border-zinc-800 hover:border-sky-500"
                :class="colWidths.resizing.value === header.id && 'border-sky-500'"
                :title="tr('Arraste para ajustar a largura (duplo clique: automática)')"
                @click.stop @mousedown="colWidths.start(header.id, $event, ($event.currentTarget as HTMLElement).parentElement)"
                @dblclick.stop="colWidths.reset(header.id)"
              />
            </div>
          </div>

          <div class="relative" :style="{ height: `${virtualizer.getTotalSize()}px` }">
            <div
              v-for="v in virtualizer.getVirtualItems()" :key="tableRows[v.index].id" data-row
              class="absolute inset-x-0 cursor-default items-center border-b border-zinc-800/50"
              :class="tableRows[v.index].id === selectedUid
                ? 'bg-sky-500/10 shadow-[inset_2px_0_0_var(--color-sky-400)]'
                : tableRows[v.index].getIsSelected() ? 'bg-sky-500/5' : 'hover:bg-zinc-800/40'"
              :style="{ ...gridStyle, height: `${rowH}px`, transform: `translateY(${v.start}px)` }"
              @click="select(tableRows[v.index].original)"
              @dblclick="onAction('edit', tableRows[v.index].original)"
              @contextmenu.prevent="openMenu($event, tableRows[v.index].original)"
            >
              <div v-for="c in tableRows[v.index].getVisibleCells()" :key="c.id" class="flex min-w-0 items-center truncate px-3">
                <FlexRender :render="c.column.columnDef.cell" :props="c.getContext()" />
              </div>
            </div>
          </div>

          <div v-if="!loading && !filtered.length" class="grid place-items-center py-24 text-center text-sm text-zinc-500">
            <div>
              <p class="text-zinc-300">{{ tr('Nenhum {k} encontrado', { k: kind.kind }) }}</p>
              <p v-if="search" class="mt-1 text-xs">{{ tr('Nada corresponde a “{q}”.', { q: search }) }}
                <button class="text-sky-400 hover:underline" @click="search = ''">{{ tr('Limpar busca') }}</button></p>
              <p v-else-if="selectedNamespaces.length && kind.namespaced" class="mt-1 text-xs">{{ tr('Filtrando {ns}.', { ns: selectedNamespaces.join(', ') }) }}
                <button class="text-sky-400 hover:underline" @click="selectedNamespaces = []">{{ tr('Ver todos os namespaces') }}</button></p>
            </div>
          </div>
        </div>
      </div>
    </div>

    <PeekDrawer
      v-if="peek" :key="`${peek.kind.resource}/${peek.namespace}/${peek.name}`"
      :cluster="cluster" :kind="peek.kind" :name="peek.name" :namespace="peek.namespace"
      :back="detailsRow?.name"
      @close="peek = null; selectedUid = ''" @back="peek = null" @open="openPeekInList"
      @action="(a, r, k) => { if (a === 'edit') peek = null; emit('action', a, r, k) }"
      @navigate="openPeek" @container="(a, c, r) => emit('container', a, c, r)"
    />
    <DetailsDrawer
      v-else-if="detailsRow" :key="detailsRow.uid"
      :cluster="cluster" :kind="kind" :row="detailsRow" :columns="columns" :usage="usageOf(detailsRow)"
      :gone="!liveSelected"
      @close="selectedUid = ''" @action="onAction" @navigate="openPeek"
      @container="(a, c, r) => emit('container', a, c, r)"
    />

    <ContextMenu
      v-if="menu" :x="menu.x" :y="menu.y" :items="menuItems" :title="menu.row.name"
      @select="onAction($event, menu!.row)" @close="menu = null"
    />

    <!-- Column chooser -->
    <Teleport to="body">
      <div v-if="colMenu" class="fixed inset-0 z-[55]" @mousedown.self="colMenu = null">
        <div class="absolute w-56 rounded-lg border border-zinc-800 bg-zinc-900 py-1 text-xs shadow-2xl shadow-black/60" :style="{ left: `${Math.max(8, colMenu.x)}px`, top: `${colMenu.y}px` }">
          <div class="px-3 pt-1 pb-2 text-[0.6875rem] text-zinc-500">{{ tr('Colunas visíveis') }}</div>
          <label
            v-for="c in table.getAllLeafColumns().filter((c) => c.getCanHide())" :key="c.id"
            class="flex cursor-pointer items-center gap-2 px-3 py-1.5 hover:bg-zinc-800"
          >
            <input type="checkbox" class="accent-sky-500" :checked="c.getIsVisible()" @change="c.toggleVisibility()" />
            {{ typeof c.columnDef.header === 'string' ? c.columnDef.header : c.id }}
          </label>
          <div class="mt-1 border-t border-zinc-800 px-3 pt-2 pb-1">
            <button class="text-zinc-400 hover:text-zinc-100" @click="table.setColumnVisibility({})">{{ tr('Restaurar padrão') }}</button>
          </div>
        </div>
      </div>
    </Teleport>
  </div>
</template>
