import { defineStore } from 'pinia'
import { computed, markRaw, reactive, ref } from 'vue'
import { ListContexts, Connect, Disconnect, Namespaces } from '../../wailsjs/go/api/ClusterAPI'
import { Catalog, RefreshCatalog } from '../../wailsjs/go/api/ResourceAPI'
import { NamespaceProjects } from '../../wailsjs/go/api/RancherAPI'
import type { api, cluster, resources } from '../../wailsjs/go/models'
import { errMsg, on } from '@/lib/bridge'

const CATEGORY_ORDER = [
  'Nodes', 'Workloads', 'Config', 'Network', 'Storage', 'Namespaces', 'Events',
  'Access Control', 'Custom Resources', 'Other',
]

/** What the UI keeps per connected cluster (two can be on screen at once). */
export interface Session {
  server: api.ServerInfo | null
  catalog: resources.Kind[]
  namespaces: string[]
  selectedNamespaces: string[] // [] = all namespaces
  projects: Record<string, string> // namespace -> Rancher Project (Rancher clusters only)
}

/**
 * The "active cluster" lives only here: it is the one the sidebar, dock and
 * status bar act on. Backend calls always pass the context name, and each
 * connected cluster keeps its own session data, so switching is instant.
 */
export const useClusters = defineStore('clusters', () => {
  const contexts = ref<cluster.ContextInfo[]>([])
  const active = ref('')
  const sessions = reactive<Record<string, Session>>({})
  const connecting = ref('')
  const error = ref('')
  const failed = ref('') // context whose connection failed (to retry after a Rancher login)

  const current = computed(() => sessions[active.value])
  const server = computed(() => current.value?.server ?? null)
  const catalog = computed(() => current.value?.catalog ?? [])
  const namespaces = computed(() => current.value?.namespaces ?? [])
  const projects = computed(() => current.value?.projects ?? {})
  const selectedNamespaces = computed({
    get: () => current.value?.selectedNamespaces ?? [],
    set: (v: string[]) => setNamespaces(active.value, v),
  })

  // Namespace selection is remembered per cluster (per-viewer convenience).
  function setNamespaces(name: string, v: string[]) {
    const s = sessions[name]
    if (!s) return
    s.selectedNamespaces = v
    try { localStorage.setItem(`leme:ns:${name}`, JSON.stringify(v)) } catch { /* storage unavailable */ }
  }

  on<cluster.ContextInfo[]>('clusters:changed', (list) => (contexts.value = list))

  async function load() {
    contexts.value = await ListContexts()
  }

  async function activate(name: string) {
    connecting.value = name
    error.value = ''
    failed.value = ''
    try {
      const server = await Connect(name) // runs exec plugins / SSO on first use
      // A failed namespace list doesn't block the connection: the filter asks again.
      const [kinds, listed] = await Promise.all([Catalog(name), Namespaces(name).catch(() => null)])
      const saved = readNs(name)
      sessions[name] = {
        server, catalog: markRaw(kinds), namespaces: listed ?? sessions[name]?.namespaces ?? [],
        selectedNamespaces: listed ? saved.filter((n) => listed.includes(n)) : saved, projects: {},
      }
      active.value = name
      try { localStorage.setItem('leme:last-cluster', name) } catch { /* storage unavailable */ }
      NamespaceProjects(name).then((p) => { if (sessions[name]) sessions[name].projects = p ?? {} }).catch(() => {})
      await load() // refresh "connected" flags
    } catch (e) {
      error.value = errMsg(e)
      failed.value = name
    } finally {
      connecting.value = ''
    }
  }

  /**
   * Close a cluster's connection (watches, log/exec streams, port-forwards).
   * Its saved tabs stay and come back on the next connect.
   */
  async function disconnect(name: string) {
    await Disconnect(name)
    delete sessions[name]
    if (active.value === name) active.value = ''
    await load()
  }

  /** Namespaces come and go while connected: read them again. */
  async function refreshNamespaces(name: string) {
    const list = await Namespaces(name).catch(() => null) // keep the last known list
    if (list && sessions[name]) sessions[name].namespaces = list
  }

  /** Switch to an already connected cluster, synchronously. */
  function focus(name: string) {
    if (sessions[name]) active.value = name
  }

  /** Resolve a Kind name (e.g. "Node", "ReplicaSet"); built-ins win over CRDs with the same name. */
  function findKind(kindName: string, name = active.value): resources.Kind | undefined {
    const matches = (sessions[name]?.catalog ?? []).filter((k) => k.kind === kindName)
    return matches.find((k) => k.category !== 'Custom Resources') ?? matches[0]
  }

  async function refreshCatalog(name = active.value) {
    const kinds = name ? await RefreshCatalog(name) : []
    if (sessions[name]) sessions[name].catalog = markRaw(kinds)
  }

  function sectionsOf(name: string) {
    const groups = new Map<string, resources.Kind[]>()
    for (const k of sessions[name]?.catalog ?? []) {
      if (!groups.has(k.category)) groups.set(k.category, [])
      groups.get(k.category)!.push(k)
    }
    return CATEGORY_ORDER.filter((c) => groups.has(c)).map((c) => ({ name: c, kinds: groups.get(c)! }))
  }
  const sections = computed(() => sectionsOf(active.value))

  return {
    contexts, active, sessions, server, catalog, namespaces, selectedNamespaces, projects, connecting, error, failed, sections,
    load, activate, disconnect, focus, refreshCatalog, findKind, sectionsOf, setNamespaces, refreshNamespaces,
  }
})

function readNs(cluster: string): string[] {
  try {
    const v = JSON.parse(localStorage.getItem(`leme:ns:${cluster}`) ?? '[]')
    return Array.isArray(v) ? v : []
  } catch {
    return []
  }
}
