// Test stand-in for src/lib/i18n.ts: Portuguese text, placeholders filled.
export const lang = { value: 'pt' }
export function tr(pt: string, vars?: Record<string, unknown>): string {
  let s = pt
  if (vars) for (const [k, v] of Object.entries(vars)) s = s.split(`{${k}}`).join(String(v))
  return s
}
export const locale = () => 'pt-BR'
