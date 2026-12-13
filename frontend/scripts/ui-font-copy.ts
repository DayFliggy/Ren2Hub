import { readdirSync, readFileSync } from 'node:fs'

import auth from '../src/i18n/locales/zh-CN/auth'
import common from '../src/i18n/locales/zh-CN/common'
import consoleMessages from '../src/i18n/locales/zh-CN/console'
import home from '../src/i18n/locales/zh-CN/home'
import setup from '../src/i18n/locales/zh-CN/setup'

// Include lazy route messages and localized server errors, excluding message
// keys and interpolation variables. User-provided text still needs fallback.
export function chineseCopy() {
  const dir = new URL(
    '../src/i18n/locales/zh-CN/server-messages/',
    import.meta.url
  )
  const messages = readdirSync(dir)
    .filter((file) => file.endsWith('.json'))
    .map((file) => JSON.parse(readFileSync(new URL(file, dir), 'utf8')))
  const characters = new Set<string>()
  function collect(value: unknown) {
    if (typeof value === 'string') {
      for (const char of value.match(
        /[\p{Script=Han}\u3000-\u303f\uff01-\uff60]/gu
      ) ?? [])
        characters.add(char)
    } else if (value && typeof value === 'object') {
      Object.values(value).forEach(collect)
    }
  }
  collect([auth, common, consoleMessages, home, setup, ...messages])
  return [...characters].sort().join('')
}
