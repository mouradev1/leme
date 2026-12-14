/**
 * A clock for "age" columns. Ages show seconds only below one minute, so the
 * clock ticks every second only while the youngest thing on screen is that
 * young, and every 10s otherwise (a minute shown up to 10s late). That spares
 * re-rendering every visible row once a second in an idle window.
 */
import { onScopeDispose, ref } from 'vue'

const SLOW_MS = 10_000

/** youngest: creation time (ms) of the youngest item shown, 0/null if none. */
export function useNow(youngest: () => number | null | undefined) {
  const now = ref(Date.now())
  const timer = window.setInterval(() => {
    const t = Date.now()
    const y = youngest()
    if ((y && t - y < 60_000) || t - now.value >= SLOW_MS) now.value = t
  }, 1000)
  onScopeDispose(() => clearInterval(timer))
  return now
}
