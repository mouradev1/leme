import { computed, ref, watch } from 'vue'

export type ThemePref = 'system' | 'dark' | 'light'

function read(): ThemePref {
  try {
    const v = localStorage.getItem('leme:theme')
    return v === 'dark' || v === 'light' || v === 'system' ? v : 'system'
  } catch {
    return 'system'
  }
}

/** Color choices. The colors live in style.css; `swatch` is only the preview. */
export const PALETTES = [
  { id: 'iris', label: 'Íris', swatch: ['#16151f', '#685bd1'] },
  { id: 'carvao', label: 'Carvão', swatch: ['#111111', '#a3a3a3'] },
  { id: 'ameixa', label: 'Ameixa', swatch: ['#171417', '#a4447d'] },
  { id: 'latao', label: 'Latão', swatch: ['#1a1917', '#9a7230'] },
  { id: 'azul', label: 'Azul', swatch: ['#1e2225', '#3a8bc9'] },
] as const
export type Palette = (typeof PALETTES)[number]['id']

function readPalette(): Palette {
  try {
    const v = localStorage.getItem('leme:palette')
    return PALETTES.find((p) => p.id === v)?.id ?? 'iris'
  } catch {
    return 'iris'
  }
}

export const palette = ref<Palette>(readPalette())
// sync: editors and terminals read the new colors right after the change.
watch(palette, (p) => {
  document.documentElement.dataset.palette = p
  try { localStorage.setItem('leme:palette', p) } catch { /* storage unavailable */ }
}, { immediate: true, flush: 'sync' })

/** A color token as #rrggbb (the minifier may shorten it to #rgb). */
export function token(name: string): string {
  const v = getComputedStyle(document.documentElement).getPropertyValue(name).trim()
  return /^#[0-9a-f]{3}$/i.test(v) ? `#${v[1]}${v[1]}${v[2]}${v[2]}${v[3]}${v[3]}` : v
}

const media = window.matchMedia('(prefers-color-scheme: light)')
const systemLight = ref(media.matches)
media.addEventListener('change', (e) => (systemLight.value = e.matches))

/** User preference (persisted). */
export const themePref = ref<ThemePref>(read())
/** What is actually applied right now. */
export const theme = computed<'dark' | 'light'>(() =>
  themePref.value === 'system' ? (systemLight.value ? 'light' : 'dark') : themePref.value)

watch(themePref, (v) => {
  try { localStorage.setItem('leme:theme', v) } catch { /* storage unavailable */ }
})
watch(theme, (t) => (document.documentElement.dataset.theme = t), { immediate: true, flush: 'sync' })

export const monacoTheme = () => (theme.value === 'light' ? 'leme-light' : 'leme-dark')

/** xterm palette per theme (ANSI colors tuned for contrast on each background). */
export function terminalTheme() {
  const id = palette.value // re-read the tokens when the color changes
  return theme.value === 'light'
    ? {
        background: '#fafafa', foreground: '#27272a', cursor: '#18181b', selectionBackground: '#bae6fd',
        black: '#27272a', red: '#be123c', green: '#047857', yellow: '#a16207', blue: '#1d4ed8',
        magenta: '#a21caf', cyan: '#0e7490', white: '#52525b',
        brightBlack: '#52525b', brightRed: '#e11d48', brightGreen: '#059669', brightYellow: '#ca8a04',
        brightBlue: '#2563eb', brightMagenta: '#c026d3', brightCyan: '#0891b2', brightWhite: '#18181b',
      }
    : { background: id ? token('--color-zinc-950') : '', foreground: '#d0d5d9', cursor: '#d0d5d9', selectionBackground: token('--color-sky-800') }
}
