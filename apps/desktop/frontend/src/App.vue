<script setup lang="ts">
import { tr } from '@/lib/i18n'
import { clusterBg, clusterInitials, clusterLabel, clusterPrefs, isProd, isReadOnly, loadPrefs, setPrefs } from '@/lib/guard'
import { computed, nextTick, onBeforeUnmount, onMounted, provide, reactive, ref, shallowRef, watch } from 'vue'
import { confirmKey, toastKey } from '@/lib/confirm'
import { storeToRefs } from 'pinia'
import { Cordon, Delete, Drain, PodContainers, Restart, Scale, SuspendCronJob, TriggerCronJob, WorkloadPods } from '../wailsjs/go/api/ResourceAPI'
import { Unsubscribe } from '../wailsjs/go/api/StreamAPI'
import type { resources } from '../wailsjs/go/models'
import Sidebar from '@/components/Sidebar.vue'
import ResourceTable from '@/components/ResourceTable.vue'
import Overview from '@/components/Overview.vue'
import Sizing from '@/components/Sizing.vue'
import HelmReleases from '@/components/HelmReleases.vue'
import YamlEditor from '@/components/YamlEditor.vue'
import Dock from '@/components/Dock.vue'
import KubeconfigManager from '@/components/KubeconfigManager.vue'
import UpdateDialog from '@/components/UpdateDialog.vue'
import PortForwardDialog from '@/components/PortForwardDialog.vue'
import PortForwards from '@/components/PortForwards.vue'
import TabStrip, { type TabLabel } from '@/components/TabStrip.vue'
import HostSlot from '@/components/HostSlot.vue'
import LogViewer from '@/components/LogViewer.vue'
import TerminalPane from '@/components/TerminalPane.vue'
import ContextMenu, { type MenuItem } from '@/components/ContextMenu.vue'
import ClusterColumn from '@/components/ClusterColumn.vue'
import { follow, pin, side, unpin } from '@/lib/side'
import {
  activeOf, closeTab as closeMainTab, dragging, ensure, forgetDock, moveTab, openTab as openMainTab,
  placeDock, placedDockIds, setView, split, unsplit, workspaces, type MainTab,
} from '@/lib/workspace'
import { dropHosts, hostOf } from '@/lib/hosts'
import { icons } from '@/lib/icons'
import { forwardRequest, forwards, forwardURL, openForward, trackForwards } from '@/lib/forward'
import { CheckUpdate } from '../wailsjs/go/api/AppAPI'
import { StopCrashes, WatchCrashes } from '../wailsjs/go/api/ClusterAPI'
import { ClipboardSetText } from '../wailsjs/runtime/runtime'
import type { update } from '../wailsjs/go/models'
import Icon from '@/components/Icon.vue'
import CommandPalette, { type PaletteItem } from '@/components/CommandPalette.vue'
import ShortcutsHelp from '@/components/ShortcutsHelp.vue'
import SettingsDialog from '@/components/SettingsDialog.vue'
import ClusterLabelDialog from '@/components/ClusterLabelDialog.vue'
import KubectlDialog from '@/components/KubectlDialog.vue'
import PodFilesDialog from '@/components/PodFilesDialog.vue'
import { objects } from '@/lib/recents'
import { donate } from '@/lib/donate'
import { zoomIn, zoomOut, zoomReset } from '@/lib/zoom'
import { useClusters } from '@/stores/clusters'
import { render, templateFor } from '@/lib/templates'
import { useRancher } from '@/stores/rancher'
import { forgetAccess } from '@/lib/access'
import { errMsg, newId, on } from '@/lib/bridge'
import type { DockTab, NavigateTarget, NewDockTab, Row, RowAction, View, ContainerAction } from '@/lib/types'

const store = useClusters()
const rancher = useRancher()
const { contexts, active, server, selectedNamespaces, connecting } = storeToRefs(store)
onMounted(() => {
  void store.load().finally(() => {
    window.dispatchEvent(new Event('leme:ready'))
    // Reopen the cluster used last time (Settings can turn this off).
    let last = '', on = true
    try { last = localStorage.getItem('leme:last-cluster') ?? ''; on = localStorage.getItem('leme:reopen') !== '0' } catch { /* storage unavailable */ }
    const known = (n: string) => store.contexts.some((c) => c.name === n)
    if (on && side.pair?.every(known)) void restorePair(...side.pair, side.focus)
    else {
      side.pair = null
      if (on && last && !store.active && known(last)) void openCluster(last)
    }
  })
  void loadPrefs()
  trackForwards()
  // New-version notice: a few seconds after startup, then again on the first
  // use of each new day (the app often stays open for days).
  setTimeout(autoCheckUpdate, 4000)
  window.addEventListener('focus', autoCheckUpdate)
  dayTimer = window.setInterval(autoCheckUpdate, 60 * 60 * 1000)
})
onBeforeUnmount(() => {
  window.removeEventListener('focus', autoCheckUpdate)
  clearInterval(dayTimer)
})

const updateInfo = shallowRef<update.Info | null>(null)
const showUpdate = ref(false)
// Automatic check: one anonymous request to GitHub's releases endpoint, at most
// once per day (off when the user disabled it or on dev builds). The dialog
// shows at most once a day; "Depois" means "remind me tomorrow".
const UPDATE_DAY_KEY = 'leme:update-checked-day'
let dayTimer = 0
let checking = false
const today = () => new Date().toLocaleDateString('sv') // YYYY-MM-DD, local time
function lastCheckDay() {
  try { return localStorage.getItem(UPDATE_DAY_KEY) ?? '' } catch { return '' }
}
async function autoCheckUpdate() {
  const day = today()
  if (checking || showUpdate.value || lastCheckDay() === day) return
  checking = true
  try {
    const i = await CheckUpdate(true)
    try { localStorage.setItem(UPDATE_DAY_KEY, day) } catch { /* try again next time */ }
    if (i.available) { updateInfo.value = i; showUpdate.value = true }
  } catch { /* offline or rate-limited: stay quiet, retry later */ } finally {
    checking = false
  }
}

async function checkUpdateNow() {
  try {
    const i = await CheckUpdate(false)
    updateInfo.value = i
    if (i.available) showUpdate.value = true
    else flash(i.latest ? tr('Você está na versão mais recente (v{a}).', { a: i.latest }) : tr('Nenhuma versão publicada ainda.'))
  } catch (e) {
    flash(tr('Não foi possível verificar atualizações: {a}', { a: errMsg(e) }))
  }
}

const showKubeconfigs = ref(false)
const rancherKeyFor = ref('') // open the clusters dialog on this Rancher's API key field
const toast = ref('')
// Server warnings of an editor that already closed: they stay until dismissed.
const notices = ref<{ id: string; title: string; text: string }[]>([])
function applied(title: string, cluster: string, warnings: string) {
  if (!warnings) return flash(tr('Aplicado com sucesso'))
  notices.value.push({ id: newId(), title: `${title} · ${clusterLabel(cluster)}`, text: warnings })
}
let toastTimer = 0
function flash(msg: string) {
  toast.value = msg
  clearTimeout(toastTimer)
  toastTimer = window.setTimeout(() => (toast.value = ''), 4500)
}

async function openCluster(name: string) {
  await store.activate(name)
  if (store.active === name) ensure(name) // first time: an Overview tab; later: the saved tabs
}

// ---- Two clusters side by side (lib/side.ts) ---------------------------------
const dual = computed(() => !!side.pair)
const columns = computed<string[]>(() => side.pair ?? (active.value ? [active.value] : []))
watch(active, follow)
// A pinned cluster that was removed from the list leaves the side by side.
watch(contexts, (list) => {
  const gone = side.pair?.find((c) => !list.some((x) => x.name === c))
  if (gone && list.length) closeSide(gone)
})
// A column holds one pane: its cluster's split joins into one (no tab is lost).
watch(columns, (cols) => {
  if (cols.length < 2) return
  for (const c of cols) unsplit(ensure(c))
}, { immediate: true, deep: true })

async function openBeside(name: string) {
  const left = side.pair?.[0] ?? active.value
  if (!left) return openCluster(name)
  if (name === left) return flash(tr('{a} já está à esquerda', { a: clusterLabel(name) }))
  await openCluster(name)
  if (store.active !== name) return // connection failed or needs a login
  ensure(left)
  pin(left, name)
}

async function restorePair(left: string, right: string, focus: 0 | 1) {
  side.pair = null
  await openCluster(left)
  if (store.active !== left) return
  await openBeside(right)
  if (side.pair) store.focus(side.pair[focus])
}

function closeSide(gone?: string) {
  const stay = unpin(gone)
  if (stay) store.focus(stay)
}

function focusColumn(c: string, pane?: number) {
  store.focus(c)
  const w = workspaces[c]
  if (w && pane !== undefined) w.focus = pane
}

function startColumnDrag(e: MouseEvent) {
  const el = panesEl.value
  if (!el) return
  e.preventDefault()
  const r = el.getBoundingClientRect()
  const move = (ev: MouseEvent) => (side.ratio = Math.min(0.7, Math.max(0.3, (ev.clientX - r.left) / r.width)))
  const up = () => {
    window.removeEventListener('mousemove', move)
    window.removeEventListener('mouseup', up)
    document.body.style.cursor = ''
  }
  document.body.style.cursor = 'col-resize'
  window.addEventListener('mousemove', move)
  window.addEventListener('mouseup', up)
}
const columnStyle = (i: number) => ({ flex: `${!dual.value ? 1 : i === 0 ? side.ratio : 1 - side.ratio} 1 0%` })

// ---- Main-area tabs and split panes (lib/workspace.ts) ----------------------
// One workspace per cluster; only each pane's active tab is mounted.
watch(active, (c) => { if (c) ensure(c) }, { immediate: true })
const ws = computed(() => (active.value ? workspaces[active.value] ?? null : null))
const focusedTab = computed(() => {
  const w = ws.value
  return w ? activeOf(w.panes[w.focus] ?? w.panes[0]) : null
})
// The sidebar shows and changes the focused pane's current tab.
const view = computed<View | null>({
  get: () => focusedTab.value?.view ?? null,
  set: (v) => {
    const w = ws.value
    if (!w || !v) return
    setView(w, w.focus, v)
  },
})
function openInNewTab(v: View) {
  const w = ws.value
  if (w) openMainTab(w, w.focus, v)
}

// Saved tabs keep the kind as it was; prefer the live catalog entry.
const kindFor = (k: resources.Kind) => store.catalog.find((c) => c.group === k.group && c.resource === k.resource) ?? k
const resourceKind = (t: MainTab, c: string) => {
  const v = t.view as Extract<View, { type: 'resource' }>
  return store.sessions[c]?.catalog.find((k) => k.group === v.kind.group && k.resource === v.kind.resource) ?? v.kind
}

function tabLabel(t: MainTab): TabLabel {
  const v = t.view
  switch (v.type) {
    case 'overview': return { title: 'Overview', icon: 'overview' }
    case 'helm': return { title: 'Helm', icon: 'Helm' }
    case 'sizing': return { title: tr('Consumo'), icon: 'sliders' }
    case 'portforwards': return { title: 'Port Forwards', icon: 'forward' }
    case 'resource': return { title: v.kind.kind, sub: t.search || undefined, icon: icons[v.kind.category] ? v.kind.category : 'list' }
    case 'dock': {
      const d = tabs.value.find((x) => x.id === v.id)
      if (d?.type === 'logs') return { title: d.title, icon: 'logs', tone: 'text-amber-400' }
      if (d?.type === 'edit') return { title: d.title, icon: 'pencil', tone: 'text-sky-400' }
      return { title: d?.title ?? 'terminal', icon: 'terminal', tone: 'text-emerald-400' }
    }
  }
}

function closeMain(pane: number, id: string) {
  const w = ws.value
  const t = w?.panes[pane]?.tabs.find((x) => x.id === id)
  if (!w || !t) return
  if (t.view.type === 'dock') closeDockTab(t.view.id) // closing a stream's tab ends the stream
  else closeMainTab(w, pane, id)
}

// Split divider: drag to resize, double-click to center.
const panesEl = ref<HTMLElement | null>(null)
function startSplitDrag(e: MouseEvent) {
  const w = ws.value
  if (!w || !panesEl.value) return
  e.preventDefault()
  const r = panesEl.value.getBoundingClientRect()
  const move = (ev: MouseEvent) => (w.ratio = Math.min(0.8, Math.max(0.2, (ev.clientX - r.left) / r.width)))
  const up = () => {
    window.removeEventListener('mousemove', move)
    window.removeEventListener('mouseup', up)
    document.body.style.cursor = ''
  }
  document.body.style.cursor = 'col-resize'
  window.addEventListener('mousemove', move)
  window.addEventListener('mouseup', up)
}
const paneStyle = (c: string, pi: number) => {
  const w = workspaces[c]
  return w.panes.length > 1 ? { flex: `${pi === 0 ? w.ratio : 1 - w.ratio} 1 0%` } : { flex: '1 1 0%' }
}

// Drop targets while a tab is dragged: beside (opens the split), or into a pane.
// Tabs never cross clusters: only the focused cluster (the drag's) accepts them.
function dropZones(c: string, pi: number): ('here' | 'beside')[] {
  const w = ws.value, d = dragging.value
  if (!w || !d || c !== active.value) return []
  if (dual.value) return d.src === 'dock' ? ['here'] : []
  if (w.panes.length === 1) {
    const zones: ('here' | 'beside')[] = []
    if (d.src === 'dock') zones.push('here')
    if (d.src === 'dock' || w.panes[0].tabs.length > 1) zones.push('beside')
    return zones
  }
  return d.src === 'dock' || d.pane !== pi ? ['here'] : []
}
function dropOnPane(pi: number, zone: 'here' | 'beside', at?: number) {
  const w = ws.value, d = dragging.value
  dragging.value = null
  if (!w || !d) return
  const to = zone === 'beside' ? w.panes.length : pi
  if (d.src === 'dock') placeDock(w, to, d.id)
  else moveTab(w, d.pane, d.id, to, at)
}
// A drag whose source element moved/unmounted may never fire dragend.
const endDrag = () => setTimeout(() => (dragging.value = null))
onMounted(() => { window.addEventListener('dragend', endDrag, true); window.addEventListener('drop', endDrag, true) })
onBeforeUnmount(() => { window.removeEventListener('dragend', endDrag, true); window.removeEventListener('drop', endDrag, true) })

// Right-click menus for main tabs and dock tabs (the no-drag way to do it all).
const tabMenu = shallowRef<{ x: number; y: number; title: string; items: MenuItem<string>[]; run: (v: string) => void } | null>(null)
function openMainMenu(e: MouseEvent, pane: number, id: string) {
  const w = ws.value
  const t = w?.panes[pane]?.tabs.find((x) => x.id === id)
  if (!w || !t) return
  const isDock = t.view.type === 'dock'
  const items: MenuItem<string>[] = []
  if (w.panes.length > 1) items.push({ value: 'move', label: tr('Mover para o outro painel') })
  else if (!dual.value && w.panes[0].tabs.length > 1) items.push({ value: 'beside', label: tr('Abrir ao lado') })
  if (!isDock) items.push({ value: 'dup', label: 'Duplicar aba' })
  if (isDock) items.push({ value: 'dock', label: tr('Voltar para o dock') })
  items.push({ value: 'close', label: tr('Fechar aba'), separatorBefore: true })
  if (w.panes[pane].tabs.length > 1) items.push({ value: 'others', label: tr('Fechar as outras abas') })
  tabMenu.value = {
    x: e.clientX, y: e.clientY, title: tabLabel(t).title, items,
    run: (v) => {
      if (v === 'move') moveTab(w, pane, id, pane === 0 ? 1 : 0)
      else if (v === 'beside') moveTab(w, pane, id, w.panes.length)
      else if (v === 'dup') openMainTab(w, pane, t.view, t.search)
      else if (v === 'dock' && t.view.type === 'dock') backToDock(t.view.id)
      else if (v === 'close') closeMain(pane, id)
      else if (v === 'others') for (const o of [...w.panes[pane].tabs]) if (o.id !== id) closeMain(pane, o.id)
    },
  }
}
// Right-click a cluster: connect / open / disconnect.
function openClusterMenu(e: MouseEvent, name: string) {
  const c = contexts.value.find((x) => x.name === name)
  if (!c) return
  const items: MenuItem<string>[] = []
  if (!c.connected) items.push({ value: 'connect', label: tr('Conectar') })
  else if (name !== active.value) items.push({ value: 'connect', label: tr('Abrir') })
  if (side.pair?.includes(name)) items.push({ value: 'unpin', label: tr('Tirar do lado a lado') })
  else if (active.value && name !== active.value) items.push({ value: 'pin', label: tr('Abrir lado a lado') })
  if (c.connected) items.push({ value: 'disconnect', label: tr('Desconectar'), danger: true, separatorBefore: items.length > 0 })
  items.push(
    { value: 'label', label: tr('Nome e cor…'), separatorBefore: true },
    { value: 'prod', label: isProd(name) ? tr('Desmarcar produção') : tr('Marcar como produção') },
    { value: 'ro', label: isReadOnly(name) ? tr('Permitir alterações') : tr('Somente leitura') },
    { value: 'notify', label: clusterPrefs.value[name]?.notifyCrash ? tr('Parar avisos de pods caindo') : tr('Avisar quando pods caírem') },
    { value: 'copy', label: tr('Copiar nome'), separatorBefore: true },
  )
  if (rancher.serverOf(c.source)?.state === 'ok') items.push({ value: 'kubeconfig', label: tr('Copiar kubeconfig') })
  tabMenu.value = {
    x: e.clientX, y: e.clientY, title: name, items,
    run: (v) => {
      if (v === 'connect') void openCluster(name)
      else if (v === 'pin') void openBeside(name)
      else if (v === 'unpin') closeSide(name)
      else if (v === 'disconnect') disconnectCluster(name)
      else if (v === 'label') labelFor.value = name
      else if (v === 'prod') void setPrefs(name, { production: !isProd(name) }).then(() => flash(isProd(name) ? tr('{a} marcado como produção', { a: name }) : tr('{a} não é mais produção', { a: name })))
      else if (v === 'ro') void setPrefs(name, { readOnly: !isReadOnly(name) }).then(() => flash(isReadOnly(name) ? tr('{a} em somente leitura', { a: name }) : tr('{a} aceita alterações', { a: name })))
      else if (v === 'notify') {
        const on = !clusterPrefs.value[name]?.notifyCrash
        void setPrefs(name, { notifyCrash: on }).then(() => {
          if (!on) void StopCrashes(name)
          flash(on ? tr('{a}: aviso no sistema quando um pod entrar em CrashLoop ou OOMKilled (enquanto conectado)', { a: name }) : tr('{a}: avisos desligados', { a: name }))
        })
      }
      else if (v === 'copy') void ClipboardSetText(name)
      else if (v === 'kubeconfig') {
        void rancher.kubeconfig(name).then(ClipboardSetText)
          .then(() => flash(tr('Kubeconfig de {a} copiado (token próprio, revogável no Rancher)', { a: name })))
          .catch((e) => flash(errMsg(e)))
      }
    },
  }
}

// Crash notifications run in the backend for every connected cluster that has
// them on (they keep working while the window is minimized). Idempotent.
watch([contexts, clusterPrefs], () => {
  for (const c of contexts.value) {
    if (c.connected && clusterPrefs.value[c.name]?.notifyCrash) void WatchCrashes(c.name).catch(() => {})
  }
}, { immediate: true })

// Disconnect: close that cluster's streams first (a node shell removes its pod
// on close), then the session; its saved main tabs come back on reconnect.
function disconnectCluster(name: string) {
  const streams = tabs.value.filter((t) => t.cluster === name)
  const fwds = forwards.value.filter((f) => f.cluster === name)
  const run = async () => {
    for (const t of streams) closeTab(t.id)
    if (side.pair?.includes(name)) closeSide(name) // the other column stays
    await store.disconnect(name)
    forgetAccess(name) // permissions are asked again on the next connection
    flash(tr('Desconectado de {a}', { a: name }))
  }
  const parts = [
    streams.length && tr('{a} aba(s) de logs/terminal', { a: streams.length }),
    fwds.length && `${fwds.length} port-forward(s)`,
  ].filter(Boolean)
  if (parts.length) confirm(tr('Desconectar de {a}? Isso fecha {b}.', { a: name, b: parts.join(' e ') }), run)
  else void run().catch((e) => flash(errMsg(e)))
}

function openDockMenu(e: MouseEvent, id: string) {
  const w = ws.value
  const d = tabs.value.find((x) => x.id === id)
  if (!w || !d) return
  tabMenu.value = {
    x: e.clientX, y: e.clientY, title: d.title,
    items: [
      { value: 'main', label: tr('Abrir na área principal') },
      ...(!dual.value && w.panes.length === 1 ? [{ value: 'beside', label: tr('Abrir ao lado') }] : []),
      { value: 'close', label: tr('Fechar'), separatorBefore: true },
    ],
    run: (v) => {
      if (v === 'main') placeDock(w, w.focus, id)
      else if (v === 'beside') placeDock(w, w.panes.length, id)
      else if (v === 'close') closeDockTab(id)
    },
  }
}

// ---- YAML editor panel -----------------------------------------------------
// cluster: the editor is bound to the cluster it was opened in (never the
// active one), and closes when the user switches clusters.

// A link (Controlled By, Namespace...) opens in the pane it was clicked in.
function navigate(t: NavigateTarget, pane?: number) {
  const k = store.findKind(t.kind)
  if (!k) return flash(tr('Tipo {a} não encontrado neste cluster', { a: t.kind }))
  const w = ws.value
  if (!w) return
  setView(w, pane ?? w.focus, { type: 'resource', kind: k }, t.search ?? '', t.open && t.search ? `${t.namespace ?? ''}/${t.search}` : undefined)
  if (t.namespace && k.namespaced && selectedNamespaces.value.length && !selectedNamespaces.value.includes(t.namespace)) {
    selectedNamespaces.value = [t.namespace]
  }
}

const currentKind = computed(() => (view.value?.type === 'resource' ? kindFor(view.value.kind) : null))

function createTemplate(k: resources.Kind, c: string): string {
  const selected = store.sessions[c]?.selectedNamespaces ?? []
  const ns = selected.length === 1 ? selected[0] : 'default'
  const example = templateFor(k.group, k.kind)
  if (example) return render(example, ns)
  const apiVersion = k.group ? `${k.group}/${k.version}` : k.version
  const body = k.kind === 'ConfigMap' || k.kind === 'Secret' ? 'data:\n  chave: valor' : 'spec: {}'
  return `# Novo ${k.kind}: ajuste o manifesto e clique em Apply (⌘S).\n# Use "Diff" para validar no servidor antes (dry-run).\napiVersion: ${apiVersion}\nkind: ${k.kind}\nmetadata:\n  name: novo-${k.kind.toLowerCase()}\n${k.namespaced ? `  namespace: ${ns}\n` : ''}${body}\n`
}

// ---- Back / forward ---------------------------------------------------------------
// Like a browser, per cluster: each change of screen in the focused tab is a step
// (switching tabs or typing in the search is not). The search is restored too.
type Snap = { tab: string; view: View; search: string }
const histories = reactive<Record<string, { back: Snap[]; fwd: Snap[] }>>({})
const historyOf = (c: string) => histories[c]
const viewKey = (v: View) => (v.type === 'resource' ? `r:${v.kind.group}/${v.kind.resource}` : v.type === 'dock' ? `d:${v.id}` : v.type)
let lastSnap: Snap | null = null
let travelling = false
watch(() => {
  const t = focusedTab.value
  return t ? `${active.value}|${t.id}|${viewKey(t.view)}` : ''
}, () => {
  const t = focusedTab.value
  const c = active.value
  if (!t || !c) { lastSnap = null; return }
  const prev = lastSnap
  lastSnap = { tab: t.id, view: t.view, search: t.search }
  if (travelling || !prev || prev.tab !== t.id || prev.view.type === 'dock' || t.view.type === 'dock') return
  const h = (histories[c] ??= { back: [], fwd: [] })
  h.back.push(prev)
  if (h.back.length > 50) h.back.shift()
  h.fwd = []
})
// Keep the search of the current step up to date (typing is not a step).
watch(() => focusedTab.value?.search, (s) => { if (lastSnap && s !== undefined) lastSnap.search = s })
function goHistory(dir: -1 | 1) {
  const c = active.value
  const h = histories[c]
  const w = ws.value
  const cur = focusedTab.value
  if (!h || !w || !cur) return
  const from = dir < 0 ? h.back : h.fwd
  const to = dir < 0 ? h.fwd : h.back
  const snap = from.pop()
  if (!snap) return
  to.push({ tab: cur.id, view: cur.view, search: cur.search })
  travelling = true
  setView(w, w.focus, snap.view, snap.search)
  void nextTick(() => { travelling = false })
}
// Mouse back/forward buttons.
function onMouseNav(e: MouseEvent) {
  if (e.button === 3) { e.preventDefault(); goHistory(-1) }
  else if (e.button === 4) { e.preventDefault(); goHistory(1) }
}
onMounted(() => window.addEventListener('mouseup', onMouseNav))
onBeforeUnmount(() => window.removeEventListener('mouseup', onMouseNav))

// ---- Command palette (⌘K) and keyboard shortcuts --------------------------------
const showPalette = ref(false)
const showHelp = ref(false)
const showSettings = ref(false)
const labelFor = ref('') // cluster whose name/color is being edited
const kubectlFor = shallowRef<{ cluster: string; kind: resources.Kind; row: Row } | null>(null)
const filesFor = shallowRef<{ cluster: string; namespace: string; pod: string; container?: string } | null>(null)
const isMac = /Mac/i.test(navigator.platform)
const mod = isMac ? '⌘' : 'Ctrl+'

const paletteItems = computed<PaletteItem[]>(() => {
  const out: PaletteItem[] = []
  const c = active.value
  const w = ws.value
  const go = (v: View) => () => { view.value = v }
  if (c && w) {
    out.push(
      { id: 'a:overview', group: tr('Ações'), label: tr('Visão geral'), icon: 'overview', run: go({ type: 'overview' }) },
      { id: 'a:newtab', group: tr('Ações'), label: tr('Nova aba'), icon: 'plus', keys: `${mod}T`, run: () => openMainTab(w, w.focus, { type: 'overview' }) },
      dual.value
        ? { id: 'a:split', group: tr('Ações'), label: tr('Fechar o lado a lado'), icon: 'split', keys: `${mod}\\`, run: () => closeSide() }
        : { id: 'a:split', group: tr('Ações'), label: w.panes.length > 1 ? tr('Juntar a tela') : tr('Dividir a tela'), icon: 'split', keys: `${mod}\\`, run: () => (w.panes.length > 1 ? unsplit(w) : split(w)) },
      { id: 'a:term', group: tr('Ações'), label: tr('Terminal local neste cluster'), icon: 'terminal', run: newTerminal },
      { id: 'a:sizing', group: tr('Ações'), label: tr('Consumo: reservado contra usado'), icon: 'sliders', run: go({ type: 'sizing' }) },
      { id: 'a:helm', group: tr('Ações'), label: 'Helm releases', icon: 'list', run: go({ type: 'helm' }) },
      { id: 'a:pf', group: tr('Ações'), label: tr('Port-forwards ativos'), icon: 'forward', run: go({ type: 'portforwards' }) },
      { id: 'a:prod', group: tr('Ações'), label: isProd(c) ? tr('Desmarcar produção') : tr('Marcar este cluster como produção'), icon: 'ban', run: () => void setPrefs(c, { production: !isProd(c) }) },
      { id: 'a:ro', group: tr('Ações'), label: isReadOnly(c) ? tr('Permitir alterações neste cluster') : tr('Somente leitura neste cluster'), icon: 'ban', run: () => void setPrefs(c, { readOnly: !isReadOnly(c) }) },
    )
    const obj = (o: { kind: string; name: string; namespace: string }) => () => navigate({ kind: o.kind, search: o.name, namespace: o.namespace, open: true })
    for (const o of objects.pinned[c] ?? []) out.push({ id: `p:${o.kind}/${o.namespace}/${o.name}`, group: tr('Fixados'), label: o.name, sub: `${o.kind}${o.namespace ? ` · ${o.namespace}` : ''}`, icon: 'pin', run: obj(o) })
    for (const o of objects.recent[c] ?? []) out.push({ id: `r:${o.kind}/${o.namespace}/${o.name}`, group: tr('Recentes'), label: o.name, sub: `${o.kind}${o.namespace ? ` · ${o.namespace}` : ''}`, icon: 'refresh', run: obj(o) })
    for (const k of store.catalog) out.push({ id: `k:${k.group}/${k.resource}`, group: tr('Recursos'), label: k.kind, sub: k.group || 'core', icon: icons[k.category] ? k.category : 'list', run: go({ type: 'resource', kind: k }) })
  }
  out.push({ id: 'a:add', group: tr('Ações'), label: tr('Adicionar cluster (kubeconfig ou Rancher)'), icon: 'plus', run: () => { rancherKeyFor.value = ''; showKubeconfigs.value = true } })
  out.push({ id: 'a:zoomin', group: tr('Ações'), label: tr('Aumentar a interface'), icon: 'plus', keys: `${mod}+`, run: zoomIn })
  out.push({ id: 'a:zoomout', group: tr('Ações'), label: tr('Diminuir a interface'), icon: 'collapse', keys: `${mod}-`, run: zoomOut })
  out.push({ id: 'a:zoomreset', group: tr('Ações'), label: tr('Tamanho normal da interface'), icon: 'refresh', keys: `${mod}0`, run: zoomReset })
  out.push({ id: 'a:settings', group: tr('Ações'), label: tr('Ajustes'), sub: 'English / Português', icon: 'sliders', run: () => (showSettings.value = true) })
  out.push({ id: 'a:coffee', group: tr('Ações'), label: tr('Pague um café'), sub: tr('apoie o projeto'), icon: 'coffee', run: donate })
  out.push({ id: 'a:help', group: tr('Ações'), label: tr('Atalhos de teclado'), icon: 'keyboard', keys: '?', run: () => (showHelp.value = true) })
  for (const x of contexts.value) if (x.name !== c) out.push({ id: `c:${x.name}`, group: tr('Clusters'), label: clusterLabel(x.name), sub: [clusterLabel(x.name) !== x.name ? x.name : '', x.connected ? tr('conectado') : ''].filter(Boolean).join(' · ') || undefined, icon: 'monitor', run: () => void openCluster(x.name) })
  if (c) for (const x of contexts.value) if (!columns.value.includes(x.name)) out.push({ id: `b:${x.name}`, group: tr('Clusters'), label: tr('{a}: abrir lado a lado', { a: clusterLabel(x.name) }), icon: 'split', run: () => void openBeside(x.name) })
  return out
})

function onPaletteObject(h: resources.SearchHit, logs: boolean) {
  if (logs) {
    const k = store.findKind(h.kind)
    if (k) return void onAction('logs', { uid: '', name: h.name, namespace: h.namespace, cells: [] } as unknown as Row, k)
  }
  navigate({ kind: h.kind, search: h.name, namespace: h.namespace, open: true })
}

function selectTabAt(i: number) {
  const w = ws.value
  const p = w?.panes[w.focus]
  if (p && p.tabs[i]) p.active = p.tabs[i].id
}
function cycleTab(step: number) {
  const w = ws.value
  const p = w?.panes[w.focus]
  if (!p || !p.tabs.length) return
  const i = p.tabs.findIndex((t) => t.id === p.active)
  p.active = p.tabs[(i + step + p.tabs.length) % p.tabs.length].id
}
function onGlobalKey(e: KeyboardEvent) {
  const modKey = isMac ? e.metaKey : e.ctrlKey
  const k = e.key.toLowerCase()
  const el = e.target as HTMLElement | null
  const typing = !!el?.closest?.('input,textarea,select,[contenteditable],.monaco-editor,.xterm')
  if (modKey && !e.shiftKey && k === 'k') { e.preventDefault(); showPalette.value = !showPalette.value; return }
  if (showPalette.value || dialog.value) return
  const w = ws.value
  if (modKey && w) {
    if (!e.shiftKey && e.key === '[' && !typing) { e.preventDefault(); goHistory(-1); return }
    if (!e.shiftKey && e.key === ']' && !typing) { e.preventDefault(); goHistory(1); return }
    if (k === 't' && !e.shiftKey) { e.preventDefault(); openMainTab(w, w.focus, { type: 'overview' }); return }
    if (k === 'w' && !e.shiftKey) {
      e.preventDefault()
      const p = w.panes[w.focus]
      if (p?.active) closeMain(w.focus, p.active)
      return
    }
    if (e.key === '\\') { e.preventDefault(); dual.value ? closeSide() : w.panes.length > 1 ? unsplit(w) : split(w); return }
    if (/^[1-9]$/.test(e.key) && !e.shiftKey) { e.preventDefault(); selectTabAt(Number(e.key) - 1); return }
    if (e.shiftKey && (e.key === ']' || e.key === '}')) { e.preventDefault(); cycleTab(1); return }
    if (e.shiftKey && (e.key === '[' || e.key === '{')) { e.preventDefault(); cycleTab(-1); return }
  }
  if (!typing && !modKey && e.key === '?') { e.preventDefault(); showHelp.value = !showHelp.value }
  else if (e.key === 'Escape' && showHelp.value) showHelp.value = false
}
onMounted(() => window.addEventListener('keydown', onGlobalKey))
// Interface size, like VS Code: ⌘= / ⌘- / ⌘0 (Ctrl elsewhere), even while typing.
function onZoomKey(e: KeyboardEvent) {
  if (!(isMac ? e.metaKey : e.ctrlKey) || e.altKey) return
  if (e.key === '=' || e.key === '+') { e.preventDefault(); e.stopPropagation(); zoomIn() }
  else if (e.key === '-' || e.key === '_') { e.preventDefault(); e.stopPropagation(); zoomOut() }
  else if (e.key === '0') { e.preventDefault(); e.stopPropagation(); zoomReset() }
}
onMounted(() => window.addEventListener('keydown', onZoomKey, true))
onBeforeUnmount(() => window.removeEventListener('keydown', onZoomKey, true))
onBeforeUnmount(() => window.removeEventListener('keydown', onGlobalKey))

// ---- Dock --------------------------------------------------------------------
const tabs = ref<DockTab[]>([])
// One active tab and maximize state per cluster: side by side, each column has
// its own dock, so two clusters' logs and terminals stay on screen together.
const activeTabs = reactive<Record<string, string>>({})
const maxed = reactive<Record<string, boolean>>({})
// Tabs are bound to the cluster they were opened in. Switching clusters shows
// only that cluster's tabs; the others stay alive (hidden) and come back.
// A tab moved to a main-area pane leaves the dock's bar while it's there.
const placed = computed(() => placedDockIds())
const dockTabs = computed(() => tabs.value.filter((t) => !placed.value.has(t.id)))
const clusterTabs = (c: string) => dockTabs.value.filter((t) => t.cluster === c)
const lastTabOf = (c: string) => clusterTabs(c).at(-1)?.id ?? ''
watch(placed, (p) => {
  for (const c of Object.keys(activeTabs)) if (p.has(activeTabs[c])) activeTabs[c] = lastTabOf(c)
})
function backToDock(id: string) {
  forgetDock(id)
  const t = tabs.value.find((x) => x.id === id)
  if (t) activeTabs[t.cluster] = id
}
// Hosts of closed tabs go once their components have unmounted.
watch(() => tabs.value.map((t) => t.id), (ids) => dropHosts(new Set(ids)), { flush: 'post' })
// c: the cluster the tab belongs to; pass it when asking the backend came first,
// since the focused cluster may have changed in the meantime.
function openTab(t: NewDockTab, c = active.value) {
  // The same logs again: go back to the open tab instead of a second stream.
  if (t.type === 'logs') {
    const key = (x: { pod: string; container: string }[]) => x.map((p) => `${p.pod}/${p.container}`).sort().join(',')
    const same = tabs.value.find((o) => o.type === 'logs' && o.cluster === c && o.namespace === t.namespace
      && !!o.previous === !!t.previous && key(o.targets) === key(t.targets))
    if (same) { activeTabs[c] = same.id; return }
  }
  const tab = { ...t, cluster: c } as DockTab
  tabs.value.push(tab)
  activeTabs[c] = tab.id
}
function closeTab(id: string) {
  const c = tabs.value.find((t) => t.id === id)?.cluster
  forgetDock(id)
  tabs.value = tabs.value.filter((t) => t.id !== id) // unmount => unsubscribe / close PTY
  if (c && activeTabs[c] === id) activeTabs[c] = lastTabOf(c)
}
// YAML editing opens as a dock tab (below the list), one tab per object.
const editDirty = new Set<string>()
function openEdit(e: { kind?: resources.Ref; kindName?: string; namespace?: string; name?: string; initialYaml?: string }, c = active.value) {
  const same = e.name
    ? tabs.value.find((t) => t.type === 'edit' && t.cluster === c && t.name === e.name && t.namespace === e.namespace
      && t.kind?.group === e.kind?.group && t.kind?.resource === e.kind?.resource)
    : undefined
  if (same) { activeTabs[c] = same.id; return }
  openTab({
    id: newId(), type: 'edit', ...e,
    title: e.name ? `${e.kindName ?? ''}: ${e.name}`.replace(/^: /, '') : tr('Novo {k}', { k: e.kindName ?? '' }),
  }, c)
}
/** Close a dock tab; an editor with unapplied changes asks first. */
function closeDockTab(id: string) {
  if (!editDirty.has(id)) return closeTab(id)
  const t = tabs.value.find((x) => x.id === id)
  confirm(tr('Fechar {a} sem aplicar as alterações?', { a: t?.title ?? '' }), async () => { editDirty.delete(id); closeTab(id) }, true)
}
const newTerminal = (c = active.value) => openTab({ id: newId(), type: 'shell', title: `local · ${c}` }, c)

// ---- Confirm / prompt dialog -------------------------------------------------
// typeName: production clusters ask for the cluster name before risky actions.
const dialog = ref<{ cluster: string; title: string; input?: number; danger?: boolean; typeName?: string; run: (n?: number) => Promise<void> } | null>(null)
const typed = ref('')
watch(dialog, () => (typed.value = ''))
const dialogReady = computed(() => !dialog.value?.typeName || typed.value.trim() === dialog.value.typeName)
async function confirmDialog() {
  const d = dialog.value!
  if (!dialogReady.value) return
  dialog.value = null
  try { await d.run(d.input) } catch (e) { flash(errMsg(e)) }
}
const confirm = (title: string, run: () => Promise<void>, danger = false) =>
  (dialog.value = { cluster: active.value, title, run, danger, typeName: danger && isProd(active.value) ? active.value : undefined })
provide(confirmKey, confirm)
provide(toastKey, (m: string) => flash(m))
// A pending confirmation (delete, drain, node shell...) belongs to the cluster
// it was asked in: never let it be confirmed while looking at another cluster.
watch(active, (c) => { if (dialog.value && dialog.value.cluster !== c) dialog.value = null })

// kind: the object's own kind (a node opened from the pod list is a Node).
async function onAction(action: RowAction, row: Row, kind?: resources.Kind) {
  const k = kind ?? currentKind.value!
  const c = active.value
  const ns = row.namespace ?? ''
  switch (action) {
    case 'edit':
      openEdit({ kind: k, kindName: k.kind, namespace: ns || undefined, name: row.name })
      break
    case 'logs':
      if (k.group === '' && k.resource === 'pods') {
        const pc = await PodContainers(c, ns, row.name).catch((e) => (flash(errMsg(e)), null))
        if (!pc?.containers?.length) return
        openTab({ id: newId(), type: 'logs', title: row.name, namespace: ns, targets: pc.containers.map((ct) => ({ pod: row.name, container: ct })) }, c)
      } else {
        // Workload (Deployment, StatefulSet, DaemonSet, ReplicaSet, Job): all its pods.
        const w = await WorkloadPods(c, k, ns, row.name).catch((e) => (flash(errMsg(e)), null))
        if (!w) return
        if (!w.targets?.length) return flash(tr('{a} {b} não tem pods no momento', { a: k.kind, b: row.name }))
        openTab({
          id: newId(), type: 'logs', title: `${k.kind.toLowerCase()} ${row.name}`, namespace: ns, targets: w.targets,
          note: w.total > w.targets.length ? tr('mostrando {a} de {b} streams', { a: w.targets.length, b: w.total }) : undefined,
        }, c)
      }
      break
    case 'shell': {
      const pc = await PodContainers(c, ns, row.name).catch((e) => (flash(errMsg(e)), null))
      if (!pc?.containers?.length) return
      openTab({ id: newId(), type: 'shell', title: row.name, target: { namespace: ns, pod: row.name, container: pc.containers[0], command: [] } }, c)
      break
    }
    case 'portforward':
      openForward({ cluster: c, kind: k.resource === 'services' ? 'service' : 'pod', namespace: ns, name: row.name })
      break
    case 'nodeshell':
      confirm(
        tr('Abrir um shell root no node {a}? O Leme cria um pod privilegiado temporário em kube-system nesse node (acesso total à máquina) e o remove ao fechar o terminal.', { a: row.name }),
        async () => openTab({ id: newId(), type: 'shell', title: `node ${row.name}`, node: row.name }),
        true,
      )
      break
    case 'restartpod':
      // A controlled pod comes back right away; a bare pod would just be gone.
      if (row.owner) {
        confirm(tr('Reiniciar o pod {a}? Ele é excluído e o {k} {o} cria outro no lugar.', { a: row.name, k: row.owner.kind, o: row.owner.name }),
          async () => { await Delete(c, k, ns, row.name, false); flash(tr('{a} reiniciando', { a: row.name })) }, isProd(c))
      } else {
        confirm(tr('O pod {a} não tem controlador: excluir não cria outro no lugar. Excluir mesmo assim?', { a: row.name }),
          async () => { await Delete(c, k, ns, row.name, false); flash(tr('{a} excluído', { a: row.name })) }, true)
      }
      break
    case 'kubectl':
      kubectlFor.value = { cluster: c, kind: k, row }
      break
    case 'files':
      filesFor.value = { cluster: c, namespace: ns, pod: row.name }
      break
    case 'delete':
      confirm(tr('Excluir {a} {b}?', { a: k.kind, b: row.name }), async () => { await Delete(c, k, ns, row.name, false); flash(tr('{a} excluído', { a: row.name })) }, true)
      break
    case 'scale':
      dialog.value = { cluster: c, title: tr('Escalar {a} para quantas réplicas?', { a: row.name }), input: 1, typeName: isProd(c) ? c : undefined,
        run: async (n) => { await Scale(c, k, ns, row.name, n ?? 0); flash(tr('{a} → {b} réplica(s)', { a: row.name, b: n })) } }
      break
    case 'restart':
      confirm(tr('Reiniciar (rollout restart) {a}?', { a: row.name }), async () => { await Restart(c, k, ns, row.name); flash(tr('{a} reiniciando', { a: row.name })) }, isProd(c))
      break
    case 'runnow':
      confirm(tr('Executar o CronJob {a} agora? Um Job é criado a partir do modelo dele, fora do agendamento.', { a: row.name }),
        async () => { const job = await TriggerCronJob(c, ns, row.name); flash(tr('Job {a} criado', { a: job })) }, isProd(c))
      break
    case 'suspend':
    case 'resume': {
      const run = async () => {
        await SuspendCronJob(c, ns, row.name, action === 'suspend')
        flash(action === 'suspend' ? tr('{a}: agendamento suspenso', { a: row.name }) : tr('{a}: agendamento retomado', { a: row.name }))
      }
      if (action === 'suspend' || isProd(c)) {
        confirm(action === 'suspend'
          ? tr('Suspender o agendamento de {a}? Jobs já em execução continuam; novos não são criados até retomar.', { a: row.name })
          : tr('Retomar o agendamento de {a}?', { a: row.name }), run, isProd(c))
      } else await run().catch((e) => flash(errMsg(e)))
      break
    }
    case 'cordon':
    case 'uncordon':
      if (isProd(c)) confirm(tr('{a} no node {b}?', { a: action === 'cordon' ? 'Cordon' : 'Uncordon', b: row.name }), async () => { await Cordon(c, row.name, action === 'cordon'); flash(`${row.name}: ${action}`) }, true)
      else await Cordon(c, row.name, action === 'cordon').then(() => flash(`${row.name}: ${action}`)).catch((e) => flash(errMsg(e)))
      break
    case 'drain':
      confirm(tr('Drain do node {a}? Todos os pods serão removidos (respeitando PDBs).', { a: row.name }), async () => {
        const id = newId()
        const off = on<{ type: string; message: string }>(`drain:${id}`, (ev) => {
          flash(ev.type === 'done' ? tr('{a} drenado', { a: row.name }) : ev.message)
          if (ev.type !== 'progress') { off(); void Unsubscribe(id) }
        })
        await Drain(id, c, row.name, { force: false, deleteEmptyDirData: true, gracePeriodSeconds: -1, timeoutSeconds: 0, disableEviction: false })
      }, true)
      break
  }
}

// Per-container actions from the Pod details panel.
function onContainer(action: ContainerAction, container: string, row: Row) {
  const ns = row.namespace ?? ''
  if (action === 'files') {
    filesFor.value = { cluster: active.value, namespace: ns, pod: row.name, container }
    return
  }
  if (action === 'shell') {
    openTab({ id: newId(), type: 'shell', title: `${row.name}/${container}`, target: { namespace: ns, pod: row.name, container, command: [] } })
  } else {
    openTab({
      id: newId(), type: 'logs', title: `${row.name}/${container}${action === 'previous' ? ` ${tr('(anterior)')}` : ''}`,
      namespace: ns, targets: [{ pod: row.name, container }], previous: action === 'previous',
    })
  }
}

function bulkDelete(rows: Row[], k: resources.Kind) {
  const c = active.value
  confirm(tr('Excluir {a} {b}(s)?', { a: rows.length, b: k.kind }), async () => {
    const res = await Promise.allSettled(rows.map((r) => Delete(c, k, r.namespace ?? '', r.name, false)))
    const failed = res.filter((r) => r.status === 'rejected').length
    flash(failed ? tr('{a} excluído(s), {b} falha(s)', { a: rows.length - failed, b: failed }) : tr('{a} excluído(s)', { a: rows.length }))
  }, true)
}


const nsLabel = computed(() => (selectedNamespaces.value.length ? selectedNamespaces.value.join(', ') : tr('todos os namespaces')))
</script>

<template>
  <div class="flex h-full flex-col bg-zinc-950 text-zinc-200">
    <div
      v-if="!dual && active && (isProd(active) || isReadOnly(active))"
      class="flex h-5 shrink-0 items-center justify-center gap-2 text-xs font-semibold"
      :class="isProd(active) ? 'bg-rose-700 text-rose-50' : 'bg-zinc-800 text-zinc-300'"
    >
      <span v-if="isProd(active)">{{ tr('Produção') }} · {{ clusterLabel(active) }}</span>
      <span v-if="isReadOnly(active)">{{ isProd(active) ? '· ' : '' }}{{ tr('somente leitura') }}{{ isProd(active) ? '' : ` · ${active}` }}</span>
    </div>
    <div class="flex min-h-0 flex-1">
      <Sidebar v-model:view="view" @settings="showSettings = true" @open-tab="openInNewTab" @navigate="(n) => navigate(n)" @cluster-menu="openClusterMenu" @add-kubeconfig="rancherKeyFor = ''; showKubeconfigs = true" @rancher-key="(u) => { rancherKeyFor = u; showKubeconfigs = true }" @open-cluster="openCluster" @open-beside="openBeside" :pair="side.pair" :update-available="!!updateInfo?.available" @check-update="checkUpdateNow" />

      <main class="flex min-w-0 flex-1 flex-col">
        <div v-show="dual || !maxed[active]" class="flex min-h-0 flex-1">
          <section ref="panesEl" class="flex min-w-0 flex-1">
            <template v-if="columns.length">
              <template v-for="(c, ci) in columns" :key="c">
                <div
                  v-if="ci > 0" class="relative z-30 -mx-0.5 w-1 shrink-0 cursor-col-resize bg-zinc-700 transition-colors hover:bg-sky-500/50"
                  :title="tr('Arraste para redimensionar (duplo clique: metade)')" @mousedown="startColumnDrag" @dblclick="side.ratio = 0.5"
                />
                <ClusterColumn
                  :cluster="c" :dual="dual" :focused="c === active" :maximized="dual && !!maxed[c]" :style="columnStyle(ci)"
                  @focus="focusColumn(c)" @close="closeSide(c)" @menu="(e) => openClusterMenu(e, c)"
                >
                  <template v-for="(p, pi) in workspaces[c]?.panes ?? []" :key="pi">
                    <div
                      v-if="pi > 0" class="relative z-10 -mx-0.5 w-1 shrink-0 cursor-col-resize bg-zinc-800 transition-colors hover:bg-sky-500/50"
                      :title="tr('Arraste para redimensionar (duplo clique: metade)')" @mousedown="startSplitDrag" @dblclick="workspaces[c].ratio = 0.5"
                    />
                    <div class="flex min-w-0 flex-col" :style="paneStyle(c, pi)" @mousedown.capture="focusColumn(c, pi)">
                      <TabStrip
                        :pane="pi" :tabs="p.tabs" :active="p.active" :focused="!dual && workspaces[c].panes.length > 1 && workspaces[c].focus === pi" :label="tabLabel" :nav="c === active && workspaces[c].focus === pi ? { back: !!historyOf(c)?.back.length, forward: !!historyOf(c)?.fwd.length } : undefined"
                        @back="goHistory(-1)" @forward="goHistory(1)"
                        :split-state="dual ? 'none' : workspaces[c].panes.length === 1 ? 'can-split' : pi === workspaces[c].panes.length - 1 ? 'can-unsplit' : 'none'"
                        @select="(id) => { focusColumn(c, pi); p.active = id }" @close="(id) => { focusColumn(c, pi); closeMain(pi, id) }"
                        @new="focusColumn(c, pi); openMainTab(workspaces[c], pi, { type: 'overview' })" @split="split(workspaces[c])" @unsplit="unsplit(workspaces[c])"
                        @drop="(at) => { if (c === active) dropOnPane(pi, 'here', at) }" @menu="(e, id) => { focusColumn(c, pi); openMainMenu(e, pi, id) }"
                      />
                      <div class="relative min-h-0 flex-1">
                        <template v-for="t in p.tabs" :key="t.id">
                          <template v-if="t.id === p.active">
                            <HostSlot v-if="t.view.type === 'dock'" :id="t.view.id" />
                            <div v-else class="absolute inset-0">
                              <Overview v-if="t.view.type === 'overview'" :key="`overview|${c}`" :cluster="c" @navigate="(n) => { focusColumn(c, pi); navigate(n, pi) }" />
                              <HelmReleases v-else-if="t.view.type === 'helm'" :key="`helm|${c}`" :cluster="c" :focused="c === active" @confirm="(t, run, danger) => { focusColumn(c, pi); confirm(t, run, danger) }" @toast="flash" />
                              <Sizing v-else-if="t.view.type === 'sizing'" :key="`sizing|${c}`" :cluster="c" :focused="c === active" @navigate="(n) => { focusColumn(c, pi); navigate(n, pi) }" />
                              <PortForwards v-else-if="t.view.type === 'portforwards'" @toast="flash" />
                              <ResourceTable
                                v-else-if="t.view.type === 'resource'" :key="`${c}|${t.view.kind.group}/${t.view.kind.resource}`"
                                v-model:search="t.search" :cluster="c" :kind="resourceKind(t, c)"
                                :focus="t.focus" :focused="c === active && pi === workspaces[c].focus" @focus-done="t.focus = undefined"
                                @action="(a, r, k) => { focusColumn(c, pi); onAction(a, r, k ?? resourceKind(t, c)) }" @bulk-delete="(rows) => { focusColumn(c, pi); bulkDelete(rows, resourceKind(t, c)) }"
                                @navigate="(n) => { focusColumn(c, pi); navigate(n, pi) }" @container="(a, ct, r) => { focusColumn(c, pi); onContainer(a, ct, r) }"
                                @create="focusColumn(c, pi); openEdit({ kindName: resourceKind(t, c).kind, initialYaml: createTemplate(resourceKind(t, c), c) }, c)"
                              />
                            </div>
                          </template>
                        </template>
                        <div v-if="!p.tabs.length" class="grid h-full place-items-center text-sm text-zinc-500">
                          <div class="text-center">
                            <p>{{ tr('Nenhuma aba aberta.') }}</p>
                            <button class="mt-2 text-sky-400 hover:underline" @click="openMainTab(workspaces[c], pi, { type: 'overview' })">{{ tr('Abrir Overview') }}</button>
                          </div>
                        </div>

                        <!-- Drop targets while dragging a tab -->
                        <div v-if="dropZones(c, pi).length" class="absolute inset-0 z-30 flex gap-2 p-2">
                          <div
                            v-for="z in dropZones(c, pi)" :key="z"
                            class="grid flex-1 place-items-center rounded-lg border-2 border-dashed border-sky-600/50 bg-zinc-950/70 text-xs text-sky-300 backdrop-blur-[1px] [&.drop-hot]:border-sky-400 [&.drop-hot]:bg-sky-950/60"
                            @dragover.prevent="($event.currentTarget as HTMLElement).classList.add('drop-hot')"
                            @dragleave="($event.currentTarget as HTMLElement).classList.remove('drop-hot')"
                            @drop.prevent="dropOnPane(pi, z)"
                          >{{ z === 'beside' ? tr('Abrir ao lado') : workspaces[c].panes.length > 1 ? tr('Mover para este painel') : tr('Abrir aqui') }}</div>
                        </div>
                      </div>
                    </div>
                  </template>
                  <template v-if="dual" #dock>
                    <Dock
                      :active="activeTabs[c] ?? ''" :maximized="!!maxed[c]" :cluster="c" :tabs="clusterTabs(c)"
                      @update:active="(id) => (activeTabs[c] = id)" @update:maximized="(v) => (maxed[c] = v)"
                      @close="(id) => { focusColumn(c); closeDockTab(id) }" @new-terminal="focusColumn(c); newTerminal(c)"
                      @menu="(e, id) => { focusColumn(c); openDockMenu(e, id) }" @drop-back="backToDock"
                    />
                  </template>
                </ClusterColumn>
              </template>
            </template>

            <!-- Welcome -->
            <div v-else class="h-full w-full overflow-auto px-8 py-10">
              <div class="mx-auto w-full max-w-3xl">
                <h1 class="text-lg font-semibold text-zinc-100">{{ tr('Bem-vindo ao Leme') }}</h1>
                <p class="mt-1 text-sm text-zinc-500">{{ tr('Escolha um cluster para conectar. Nada é acessado até você clicar.') }}</p>
                <ul v-if="contexts.length" class="mt-5 divide-y divide-zinc-800 overflow-hidden rounded-lg border border-zinc-800">
                  <li v-for="c in contexts" :key="c.name">
                    <button
                      class="relative flex w-full items-center gap-3 px-4 py-2.5 text-left hover:bg-zinc-900"
                      @click="openCluster(c.name)" @contextmenu.prevent="openClusterMenu($event, c.name)"
                    >
                      <span v-if="isProd(c.name)" class="absolute inset-y-0 left-0 w-[3px] bg-rose-500" />
                      <span class="grid h-7 w-7 shrink-0 place-items-center rounded text-[0.6875rem] font-bold text-white" :style="{ background: clusterBg(c.name) }">{{ clusterInitials(c.name) }}</span>
                      <span class="w-52 shrink-0 truncate text-sm text-zinc-100" :title="c.name">{{ clusterLabel(c.name) }}</span>
                      <span class="min-w-0 flex-1 truncate font-mono text-xs text-zinc-500">{{ c.server }}</span>
                      <span v-if="isProd(c.name)" class="shrink-0 text-xs text-rose-400">{{ tr('Produção') }}</span>
                      <span class="w-24 shrink-0 truncate text-right text-xs text-zinc-500" :title="c.auth">{{ c.auth }}</span>
                      <span class="grid w-4 shrink-0 place-items-center">
                        <span v-if="connecting === c.name" class="h-3.5 w-3.5 animate-spin rounded-full border-2 border-zinc-600 border-t-sky-400" />
                        <Icon v-else name="chevron" :size="13" class="text-zinc-600" />
                      </span>
                    </button>
                  </li>
                </ul>
                <div class="mt-4 flex flex-wrap items-center gap-x-4 gap-y-2">
                  <button class="flex h-8 items-center gap-1.5 rounded-md border border-zinc-700 px-3 text-xs text-zinc-200 hover:bg-zinc-900" @click="showKubeconfigs = true">
                    <Icon name="plus" :size="13" /> {{ tr('Adicionar cluster') }}
                  </button>
                  <p v-if="contexts.length > 1" class="text-xs text-zinc-500">{{ tr('Para comparar dois, abra um e clique com o botão direito no outro: Abrir lado a lado.') }}</p>
                </div>
              </div>
            </div>
          </section>

        </div>

        <Dock
          v-if="active && !dual" :key="active" :active="activeTabs[active] ?? ''" :maximized="!!maxed[active]"
          :cluster="active" :tabs="dockTabs" @close="closeDockTab" @new-terminal="newTerminal()"
          @update:active="(id) => (activeTabs[active] = id)" @update:maximized="(v) => (maxed[active] = v)"
          @menu="openDockMenu" @drop-back="backToDock"
        />
      </main>
    </div>

    <!-- Status bar -->
    <footer class="flex h-6 shrink-0 items-center gap-3 border-t border-zinc-800 bg-zinc-925 px-3 text-[0.6875rem] text-zinc-500">
      <template v-if="active">
        <span class="flex items-center gap-1.5 text-zinc-300"><span class="h-1.5 w-1.5 rounded-full bg-emerald-400" />{{ active }}</span>
        <span>{{ server?.version }}</span>
        <span class="truncate">{{ server?.server }}</span>
        <button v-if="forwards.length" class="hover:text-sky-300" :title="tr('Port-forwards ativos')" @click="view = { type: 'portforwards' }">{{ forwards.length }} port-forward{{ forwards.length > 1 ? 's' : '' }}</button>
        <span class="ml-auto truncate">{{ nsLabel }}</span>
      </template>
      <span v-else>{{ tr('desconectado') }}</span>
    </footer>

    <!-- Dock streams: rendered once into stable hosts, shown in the dock or a pane.
         Each talks to ITS tab's cluster (t.cluster), never the active one. -->
    <Teleport v-for="t in tabs" :key="t.id" :to="hostOf(t.id)">
      <LogViewer v-if="t.type === 'logs'" :cluster="t.cluster" :namespace="t.namespace" :targets="t.targets" :previous="t.previous" :note="t.note" />
      <TerminalPane v-else-if="t.type === 'shell'" :cluster="t.cluster" :target="t.target" :node="t.node" />
      <YamlEditor
        v-else-if="t.type === 'edit'" :cluster="t.cluster" :kind="t.kind" :kind-name="t.kindName" :namespace="t.namespace"
        :name="t.name" :initial-yaml="t.initialYaml"
        @close="editDirty.delete(t.id); closeTab(t.id)" @dirty="(d) => (d ? editDirty.add(t.id) : editDirty.delete(t.id))"
        @applied="(_, warnings) => applied(t.title, t.cluster, warnings)"
        @template="(k) => { t.kindName = k; t.title = tr('Novo {k}', { k }) }"
      />
    </Teleport>
    <ContextMenu v-if="tabMenu" :x="tabMenu.x" :y="tabMenu.y" :title="tabMenu.title" :items="tabMenu.items" @select="tabMenu.run" @close="tabMenu = null" />

    <PortForwardDialog
      v-if="forwardRequest" :target="forwardRequest" @close="forwardRequest = null"
      @started="(f) => flash(tr('Encaminhando {a} (endereço copiado)', { a: forwardURL(f) }))"
    />
    <CommandPalette
      v-if="showPalette" :items="paletteItems" :cluster="active" :namespaces="selectedNamespaces"
      @close="showPalette = false" @object="onPaletteObject"
    />
    <ShortcutsHelp v-if="showHelp" @close="showHelp = false" />
    <SettingsDialog v-if="showSettings" @close="showSettings = false" />
    <KubectlDialog v-if="kubectlFor && active" :cluster="kubectlFor.cluster" :kind="kubectlFor.kind" :row="kubectlFor.row" @close="kubectlFor = null" @terminal="newTerminal(kubectlFor.cluster)" />
    <PodFilesDialog v-if="filesFor && active" :cluster="filesFor.cluster" :namespace="filesFor.namespace" :pod="filesFor.pod" :container="filesFor.container" @close="filesFor = null" />
    <ClusterLabelDialog v-if="labelFor" :cluster="labelFor" @close="labelFor = ''" />
    <UpdateDialog v-if="showUpdate && updateInfo" :info="updateInfo" @close="showUpdate = false" />
    <KubeconfigManager v-if="showKubeconfigs" :rancher="rancherKeyFor || undefined" @close="showKubeconfigs = false; rancherKeyFor = ''" @changed="store.load()" @connect="openCluster" />

    <!-- Dialog -->
    <div v-if="dialog" class="fixed inset-0 z-50 grid place-items-center bg-black/60 backdrop-blur-[2px]" @click.self="dialog = null">
      <div class="w-[420px] rounded-xl border border-zinc-800 bg-zinc-900 p-5 text-sm shadow-2xl">
        <p v-if="dialog.typeName" class="mb-2 text-xs font-semibold text-rose-400">{{ tr('Cluster de produção') }}</p>
        <p v-if="dual" class="mb-1 text-xs text-zinc-500">{{ tr('No cluster {a}', { a: clusterLabel(dialog.cluster) }) }}</p>
        <p class="mb-4 text-zinc-100">{{ dialog.title }}</p>
        <input
          v-if="dialog.input !== undefined" v-model.number="dialog.input" type="number" min="0" autofocus
          class="mb-4 w-full rounded-md border border-zinc-800 bg-zinc-950 px-3 py-2 outline-none focus:border-sky-600"
          @keydown.enter="confirmDialog"
        />
        <label v-if="dialog.typeName" class="mb-4 block text-xs text-zinc-400">
          {{ tr('Digite') }} <span class="font-mono text-zinc-100 select-text">{{ dialog.typeName }}</span> {{ tr('para confirmar') }}
          <input
            v-model="typed" autofocus spellcheck="false" autocomplete="off"
            class="mt-1.5 w-full rounded-md border border-zinc-800 bg-zinc-950 px-3 py-2 font-mono text-sm outline-none focus:border-rose-600"
            @keydown.enter="confirmDialog"
          />
        </label>
        <div class="flex justify-end gap-2">
          <button class="rounded-md bg-zinc-800 px-3 py-1.5 hover:bg-zinc-700" @click="dialog = null">{{ tr('Cancelar') }}</button>
          <button
            class="rounded-md px-3 py-1.5 text-white disabled:opacity-40" :disabled="!dialogReady"
            :class="dialog.danger || dialog.typeName ? 'bg-rose-600 hover:bg-rose-500' : 'bg-sky-600 hover:bg-sky-500'" @click="confirmDialog"
          >{{ tr('Confirmar') }}</button>
        </div>
      </div>
    </div>
    <div v-if="notices.length" class="fixed right-4 bottom-20 z-50 flex max-h-[60vh] w-[28rem] max-w-[92vw] flex-col gap-2 overflow-auto">
      <div v-for="n in notices" :key="n.id" role="status" class="rounded-lg border border-amber-900/60 bg-zinc-900 p-3 text-xs shadow-xl">
        <div class="flex items-start gap-2">
          <p class="min-w-0 flex-1 font-semibold text-zinc-100">{{ tr('Aplicado, com aviso') }} · {{ n.title }}</p>
          <button class="shrink-0 rounded p-0.5 text-zinc-400 hover:bg-zinc-800 hover:text-zinc-100" :title="tr('Fechar')" @click="notices = notices.filter((x) => x.id !== n.id)"><Icon name="close" :size="12" /></button>
        </div>
        <p class="mt-1 whitespace-pre-line text-amber-200 select-text">{{ n.text }}</p>
      </div>
    </div>
    <Transition enter-from-class="translate-y-2 opacity-0" leave-to-class="opacity-0" enter-active-class="transition" leave-active-class="transition">
      <div v-if="toast" class="fixed right-4 bottom-9 z-50 max-w-md rounded-lg border border-zinc-700 bg-zinc-800 px-3 py-2 text-xs shadow-xl">{{ toast }}</div>
    </Transition>
  </div>
</template>
