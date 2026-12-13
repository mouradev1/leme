/**
 * Column widths the user set by dragging a header's right edge, per resource
 * kind. Widths are kept in 100%-zoom pixels (render them with px()), so they
 * follow the interface zoom. A column without a saved width keeps its
 * automatic track; double-clicking the edge goes back to it.
 */
import { onBeforeUnmount, ref } from 'vue'
import { zoom } from '@/lib/zoom'

export const MIN_COLUMN = 48

export function useColumnWidths(key: string) {
  const storageKey = `leme:cw:${key}`
  const widths = ref<Record<string, number>>(read())
  const resizing = ref('')
  let startX = 0
  let startW = 0

  function read(): Record<string, number> {
    try {
      const v = JSON.parse(localStorage.getItem(storageKey) ?? '{}')
      return v && typeof v === 'object' ? Object.fromEntries(Object.entries(v).filter(([, w]) => typeof w === 'number' && w >= MIN_COLUMN)) as Record<string, number> : {}
    } catch {
      return {}
    }
  }
  function save() {
    try {
      if (Object.keys(widths.value).length) localStorage.setItem(storageKey, JSON.stringify(widths.value))
      else localStorage.removeItem(storageKey)
    } catch { /* storage unavailable */ }
  }

  function onMove(e: MouseEvent) {
    const w = Math.round(startW + (e.clientX - startX) / zoom.value)
    widths.value = { ...widths.value, [resizing.value]: Math.max(MIN_COLUMN, w) }
  }
  function stop() {
    if (!resizing.value) return
    resizing.value = ''
    window.removeEventListener('mousemove', onMove)
    window.removeEventListener('mouseup', stop)
    document.body.style.cursor = ''
    document.body.style.userSelect = ''
    save()
  }
  /** Start dragging the right edge of column id; cell is the header cell (its current width is the start). */
  function start(id: string, e: MouseEvent, cell: HTMLElement | null) {
    e.preventDefault()
    e.stopPropagation()
    resizing.value = id
    startX = e.clientX
    startW = widths.value[id] ?? (cell ? cell.getBoundingClientRect().width / zoom.value : 120)
    document.body.style.cursor = 'col-resize'
    document.body.style.userSelect = 'none'
    window.addEventListener('mousemove', onMove)
    window.addEventListener('mouseup', stop)
  }
  function reset(id: string) {
    const { [id]: _, ...rest } = widths.value
    widths.value = rest
    save()
  }

  onBeforeUnmount(stop)
  return { widths, resizing, start, reset }
}
