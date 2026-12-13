// Unit tests run on Node's own test runner (node --test), which strips
// TypeScript types by itself: no test framework to install. This hook only
// teaches Node what Vite knows: the "@/" alias, extensionless imports, and
// stubs for modules that need the app window (i18n).
import { register } from 'node:module'

register('./loader.mjs', import.meta.url)
