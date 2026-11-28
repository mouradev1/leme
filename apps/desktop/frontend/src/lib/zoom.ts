/**
 * Interface size, like VS Code's zoom: ⌘= / ⌘- / ⌘0 (Ctrl on Windows/Linux).
 *
 * Scales the root font size, so everything built in rem (all Tailwind sizes
 * and the converted text sizes) follows. The YAML editor, code boxes and the
 * terminal get the scaled size through their own font options, so their
 * cursor and mouse selection stay exact (a CSS zoom would offset them).
 */
import { ref, watch } from 'vue'

const KEY = 'leme:zoom'
export const ZOOM_MIN = 0.7
export const ZOOM_MAX = 1.6
const STEP = 0.1

function initial(): number {
  try {
    const v = Number(localStorage.getItem(KEY))
    if (v >= ZOOM_MIN && v <= ZOOM_MAX) return v
  } catch { /* storage unavailable */ }
  return 1
}

export const zoom = ref(initial())
const apply = (z: number) => (document.documentElement.style.fontSize = `${16 * z}px`)
apply(zoom.value)
watch(zoom, (z) => {
  apply(z)
  try { localStorage.setItem(KEY, String(z)) } catch { /* storage unavailable */ }
})

const round = (z: number) => Math.round(Math.min(ZOOM_MAX, Math.max(ZOOM_MIN, z)) * 10) / 10
export const zoomIn = () => (zoom.value = round(zoom.value + STEP))
export const zoomOut = () => (zoom.value = round(zoom.value - STEP))
export const zoomReset = () => (zoom.value = 1)
/** A pixel size at the current zoom (for canvas/editor fonts and row heights). */
export const px = (n: number) => Math.round(n * zoom.value)
