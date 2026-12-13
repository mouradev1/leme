import { onBeforeUnmount, ref } from 'vue'
import { zoom } from './zoom'

export interface PanelWidthOptions {
  /** Which side of the window the panel sits on: right panels are dragged by their left edge, left ones by their right edge. */
  side?: 'left' | 'right'
  /** Room always left for the rest of the window, in screen pixels. */
  reserve?: number
  /** Width kept in 100%-zoom pixels (render with px()), so the panel follows the interface zoom. */
  zoomed?: boolean
  max?: number
}

/**
 * Width of a side panel that the user resizes by dragging its inner edge.
 * Remembered per panel (key) across restarts.
 */
export function usePanelWidth(key: string, initial: number, min = 360, opts: PanelWidthOptions = {}) {
  const { side = 'right', reserve = 420, zoomed = false } = opts
  const storageKey = `leme:w:${key}`
  const width = ref(read() ?? initial)
  const dragging = ref(false)
  let startX = 0
  let startW = 0

  function read(): number | null {
    try {
      const v = Number(localStorage.getItem(storageKey))
      return v > 0 ? v : null
    } catch {
      return null
    }
  }

  const scale = () => (zoomed ? zoom.value : 1)
  // Always leave room for the list.
  const max = () => Math.max(min, Math.min(opts.max ?? Infinity, (window.innerWidth - reserve) / scale()))

  function onMove(e: MouseEvent) {
    const delta = (side === 'right' ? startX - e.clientX : e.clientX - startX) / scale()
    width.value = Math.min(Math.max(startW + delta, min), max())
  }
  function stop() {
    if (!dragging.value) return
    dragging.value = false
    window.removeEventListener('mousemove', onMove)
    window.removeEventListener('mouseup', stop)
    document.body.style.cursor = ''
    document.body.style.userSelect = ''
    try { localStorage.setItem(storageKey, String(Math.round(width.value))) } catch { /* ignore */ }
  }
  function start(e: MouseEvent) {
    e.preventDefault()
    dragging.value = true
    startX = e.clientX
    startW = width.value
    document.body.style.cursor = 'col-resize'
    document.body.style.userSelect = 'none'
    window.addEventListener('mousemove', onMove)
    window.addEventListener('mouseup', stop)
  }
  /** Double-click on the handle: back to the default width. */
  function reset() {
    width.value = initial
    try { localStorage.removeItem(storageKey) } catch { /* ignore */ }
  }

  onBeforeUnmount(stop)
  return { width, dragging, start, reset }
}
