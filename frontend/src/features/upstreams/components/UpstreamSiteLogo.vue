<script setup lang="ts">
import { computed, ref, watch } from 'vue'

import type { UpstreamPlatform } from '@/api/upstreams'

const props = withDefaults(
  defineProps<{
    platform: UpstreamPlatform
    name: string
    baseUrl?: string
    logoUrl?: string
    size?: number
    showPlatformBadge?: boolean
  }>(),
  {
    baseUrl: '',
    logoUrl: '',
    size: 40,
    showPlatformBadge: true,
  }
)

const imageFailed = ref(false)
watch(
  () => props.logoUrl,
  () => {
    imageFailed.value = false
  }
)

const MAX_LOGO_URL_LENGTH = 2048
const MAX_LOGO_DATA_LENGTH = 65536
const ALLOWED_RASTER_DATA_PREFIXES = [
  'data:image/png;base64,',
  'data:image/jpeg;base64,',
  'data:image/jpg;base64,',
  'data:image/webp;base64,',
  'data:image/gif;base64,',
  'data:image/x-icon;base64,',
  'data:image/vnd.microsoft.icon;base64,',
]
const SVG_BASE64_PREFIX = 'data:image/svg+xml;base64,'
const DISALLOWED_SVG_TAGS = new Set([
  'script',
  'foreignobject',
  'iframe',
  'object',
  'embed',
  'applet',
  'audio',
  'video',
  'image',
  'feimage',
  'a',
  'handler',
  'animate',
  'set',
  'animatetransform',
  'animatemotion',
])

function isPrivateOrLocalHost(hostname: string): boolean {
  const host = hostname
    .trim()
    .toLowerCase()
    .replace(/^\[|\]$/g, '')
    .replace(/\.$/, '')
  if (
    !host ||
    host === 'localhost' ||
    host.endsWith('.localhost') ||
    host.endsWith('.local') ||
    host.endsWith('.internal') ||
    host.includes('%')
  ) {
    return true
  }
  // IPv4 literal check (covers loopback 127/8, RFC1918, link-local 169.254/16, 0/8, CGNAT 100.64/10)
  const ipv4 = /^(\d{1,3})\.(\d{1,3})\.(\d{1,3})\.(\d{1,3})$/.exec(host)
  if (ipv4) {
    const octets = ipv4.slice(1).map(Number)
    if (octets.some((n) => n > 255)) return true
    const [a, b] = octets as [number, number, number, number]
    return (
      a === 0 ||
      a === 10 ||
      a === 127 ||
      (a === 169 && b === 254) ||
      (a === 172 && b >= 16 && b <= 31) ||
      (a === 192 && b === 168) ||
      (a === 100 && b >= 64 && b <= 127)
    )
  }
  // IPv6 literal check (loopback ::1, unspecified ::, ULA fc00::/7, link-local fe80::/10, IPv4-mapped ::ffff:)
  if (host.includes(':')) {
    return (
      host === '::1' ||
      host === '::' ||
      host.startsWith('fc') ||
      host.startsWith('fd') ||
      host.startsWith('fe8') ||
      host.startsWith('fe9') ||
      host.startsWith('fea') ||
      host.startsWith('feb') ||
      host.startsWith('::ffff:')
    )
  }
  return false
}

const BASE64_PATTERN = /^[A-Za-z0-9+/]+={0,2}$/

function isValidBase64Payload(payload: string): boolean {
  if (!payload || payload.length % 4 !== 0 || !BASE64_PATTERN.test(payload)) {
    return false
  }
  try {
    atob(payload)
    return true
  } catch {
    return false
  }
}

function decodeBase64Utf8(payload: string): string | null {
  if (!payload || payload.length % 4 !== 0 || !BASE64_PATTERN.test(payload)) {
    return null
  }
  try {
    const binary = atob(payload)
    const bytes = new Uint8Array(binary.length)
    for (let i = 0; i < binary.length; i += 1) {
      bytes[i] = binary.charCodeAt(i)
    }
    return new TextDecoder().decode(bytes)
  } catch {
    return null
  }
}

function hasUnsafeSvgReference(value: string): boolean {
  let compact = ''
  for (const ch of value) {
    const code = ch.charCodeAt(0)
    if (code <= 0x20 || code === 0x7f || /\s/.test(ch)) continue
    compact += ch.toLowerCase()
  }
  return (
    compact.includes('javascript:') ||
    compact.includes('vbscript:') ||
    compact.includes('data:') ||
    compact.includes('http:' + '//') ||
    compact.includes('https:' + '//') ||
    compact.includes('//') ||
    compact.includes('@import') ||
    compact.includes('expression(')
  )
}

function isSafeSvgBase64Payload(payload: string): boolean {
  const svgText = decodeBase64Utf8(payload)
  if (!svgText || svgText.length > MAX_LOGO_DATA_LENGTH) return false
  if (typeof DOMParser === 'undefined') return false
  const doc = new DOMParser().parseFromString(svgText, 'image/svg+xml')
  const root = doc.documentElement
  if (!root || root.localName.toLowerCase() !== 'svg') return false
  if (doc.getElementsByTagName('parsererror').length > 0) return false
  const elements = [root, ...Array.from(root.querySelectorAll('*'))]
  for (const el of elements) {
    const tag = el.localName.toLowerCase()
    if (DISALLOWED_SVG_TAGS.has(tag)) return false
    if (tag === 'style' && hasUnsafeSvgReference(el.textContent ?? '')) {
      return false
    }
    for (const attr of Array.from(el.attributes)) {
      const name = attr.name.toLowerCase()
      if (name === 'xmlns' || name.startsWith('xmlns:')) continue
      if (name.startsWith('on')) return false
      if (tag === 'use' && (name === 'href' || name === 'xlink:href')) {
        if (!attr.value.trim().startsWith('#')) return false
      }
      if (hasUnsafeSvgReference(attr.value)) return false
    }
  }
  return true
}

const safeLogoUrl = computed(() => {
  const raw = props.logoUrl?.trim() ?? ''
  if (!raw) return ''
  const lower = raw.toLowerCase()
  if (lower.startsWith('data:')) {
    if (raw.length > MAX_LOGO_DATA_LENGTH) return ''
    if (lower.startsWith(SVG_BASE64_PREFIX)) {
      return isSafeSvgBase64Payload(raw.slice(SVG_BASE64_PREFIX.length))
        ? raw
        : ''
    }
    const matched = ALLOWED_RASTER_DATA_PREFIXES.find((prefix) =>
      lower.startsWith(prefix)
    )
    if (!matched) return ''
    return isValidBase64Payload(raw.slice(matched.length)) ? raw : ''
  }
  if (raw.length > MAX_LOGO_URL_LENGTH) return ''
  try {
    const parsed = new URL(raw)
    if (parsed.protocol !== 'https:' && parsed.protocol !== 'http:') return ''
    if (parsed.username || parsed.password) return ''
    if (isPrivateOrLocalHost(parsed.hostname)) return ''
    if (parsed.port && parsed.port !== '80' && parsed.port !== '443') return ''
    if (props.baseUrl.trim()) {
      const base = new URL(props.baseUrl.trim())
      if (parsed.origin !== base.origin) return ''
    }
    return parsed.href
  } catch {
    return ''
  }
})

const showImage = computed(
  () => Boolean(safeLogoUrl.value) && !imageFailed.value
)

const initial = computed(() => {
  const source = props.name.trim() || props.baseUrl.replace(/^https?:\/\//i, '')
  const first = [...source][0] ?? (props.platform === 'sub2api' ? 'S' : 'N')
  return first.toUpperCase()
})

const fallbackTone = computed(() =>
  props.platform === 'sub2api'
    ? {
        bg: 'var(--status-info-soft)',
        fg: 'var(--status-info-text)',
        border: 'color-mix(in srgb, var(--status-info) 30%, transparent)',
      }
    : {
        bg: 'var(--accent-soft)',
        fg: 'var(--accent-text)',
        border: 'color-mix(in srgb, var(--accent) 32%, transparent)',
      }
)

const badgeTone = computed(() =>
  props.platform === 'sub2api'
    ? { bg: 'var(--status-info)', fg: 'var(--text-inverse)', mark: 'S' }
    : { bg: 'var(--accent)', fg: 'var(--accent-contrast)', mark: 'N' }
)
const badgeSize = computed(() => Math.max(14, Math.round(props.size * 0.36)))
</script>

<template>
  <span
    class="relative inline-flex shrink-0 items-center justify-center rounded-xl border select-none"
    :style="{
      width: `${size}px`,
      height: `${size}px`,
      background: showImage ? 'var(--surface-solid)' : fallbackTone.bg,
      color: fallbackTone.fg,
      borderColor: showImage ? 'var(--border-default)' : fallbackTone.border,
    }"
    data-upstream-site-logo
    :data-upstream-site-logo-mode="showImage ? 'image' : 'emblem'"
    aria-hidden="true"
  >
    <img
      v-if="showImage"
      :src="safeLogoUrl"
      alt=""
      referrerpolicy="no-referrer"
      loading="lazy"
      class="h-[72%] w-[72%] rounded-md object-contain"
      @error="imageFailed = true"
    />
    <span
      v-else
      class="relative flex h-full w-full items-center justify-center overflow-hidden rounded-[inherit]"
    >
      <svg
        v-if="platform === 'sub2api'"
        class="pointer-events-none absolute inset-0 h-full w-full opacity-[0.14]"
        viewBox="0 0 40 40"
        fill="none"
      >
        <circle
          cx="20"
          cy="20"
          r="14"
          stroke="currentColor"
          stroke-width="1.5"
        />
        <ellipse
          cx="20"
          cy="20"
          rx="14"
          ry="6"
          transform="rotate(-28 20 20)"
          stroke="currentColor"
          stroke-width="1.3"
        />
      </svg>
      <svg
        v-else
        class="pointer-events-none absolute inset-0 h-full w-full opacity-[0.14]"
        viewBox="0 0 40 40"
        fill="none"
      >
        <path
          d="M9 12h22M9 20h22M9 28h22"
          stroke="currentColor"
          stroke-width="1.4"
          stroke-dasharray="3 3"
        />
        <circle cx="14" cy="12" r="2.2" fill="currentColor" />
        <circle cx="26" cy="20" r="2.2" fill="currentColor" />
        <circle cx="17" cy="28" r="2.2" fill="currentColor" />
      </svg>
      <span
        class="relative font-semibold leading-none"
        :style="{ fontSize: `${Math.round(size * 0.42)}px` }"
      >
        {{ initial }}
      </span>
    </span>
    <span
      v-if="showPlatformBadge"
      class="absolute -bottom-1 -right-1 flex items-center justify-center rounded-full border-2 border-[var(--surface-solid)] font-bold leading-none shadow-xs"
      :style="{
        width: `${badgeSize}px`,
        height: `${badgeSize}px`,
        fontSize: `${Math.max(9, Math.round(badgeSize * 0.54))}px`,
        background: badgeTone.bg,
        color: badgeTone.fg,
      }"
    >
      {{ badgeTone.mark }}
    </span>
  </span>
</template>
