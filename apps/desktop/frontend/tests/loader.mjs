import { existsSync } from 'node:fs'
import { fileURLToPath, pathToFileURL } from 'node:url'

const src = new URL('../src/', import.meta.url)
const stubs = {
  '@/lib/i18n': new URL('./stubs/i18n.ts', import.meta.url).href,
}

function withExtension(url) {
  const path = fileURLToPath(url)
  for (const ext of ['', '.ts', '.js', '/index.ts']) {
    if (existsSync(path + ext) && (ext || /\.(ts|js|mjs)$/.test(path))) return pathToFileURL(path + ext).href
  }
  return null
}

export async function resolve(specifier, context, next) {
  const fromSrc = context.parentURL?.startsWith(src.href)
  // The app's i18n reads the window and talks to the backend on load.
  const stub = stubs[specifier] ?? (fromSrc && /(^|\/)i18n$/.test(specifier) && specifier.startsWith('.') ? stubs['@/lib/i18n'] : undefined)
  if (stub) return { url: stub, shortCircuit: true }
  if (specifier.startsWith('@/')) {
    const url = withExtension(new URL(specifier.slice(2), src))
    if (url) return { url, shortCircuit: true }
  }
  if (specifier.startsWith('.') && context.parentURL?.startsWith('file:')) {
    const url = withExtension(new URL(specifier, context.parentURL))
    if (url) return { url, shortCircuit: true }
  }
  return next(specifier, context)
}
