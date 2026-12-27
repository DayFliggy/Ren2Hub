import { mount } from '@vue/test-utils'
import { describe, expect, it } from 'vitest'

import UpstreamSiteLogo from '../UpstreamSiteLogo.vue'

function toBase64(text: string): string {
  return btoa(text)
}

describe('UpstreamSiteLogo URL sanitization', () => {
  const tinyPNG =
    'data:image/png;base64,iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAYAAAAfFcSJAAAADUlEQVR42mP8/5+hHgAHggJ/PchI7wAAAABJRU5ErkJggg=='
  const safeSVG =
    'data:image/svg+xml;base64,' +
    toBase64(
      '<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 32 32"><circle cx="16" cy="16" r="12" fill="#3875f6"/></svg>'
    )
  const mediumPNG = 'data:image/png;base64,' + 'A'.repeat(24000)

  it('renders same-origin public https URLs, valid raster data URIs up to 64KB, and safe SVG data URIs as image', () => {
    for (const url of [
      'https://upstream.example.com/logo.webp',
      tinyPNG,
      mediumPNG,
      safeSVG,
    ]) {
      const wrapper = mount(UpstreamSiteLogo, {
        props: {
          platform: 'newapi',
          name: 'Demo',
          baseUrl: 'https://upstream.example.com',
          logoUrl: url,
        },
      })
      expect(wrapper.attributes('data-upstream-site-logo-mode')).toBe('image')
      expect(wrapper.find('img').attributes('src')).toBe(url)
    }
  })

  const scriptSVG =
    'data:image/svg+xml;base64,' +
    toBase64(
      '<svg xmlns="http://www.w3.org/2000/svg"><script>alert(1)</script></svg>'
    )
  const onloadSVG =
    'data:image/svg+xml;base64,' +
    toBase64('<svg xmlns="http://www.w3.org/2000/svg" onload="alert(1)"></svg>')
  const externalImgSVG =
    'data:image/svg+xml;base64,' +
    toBase64(
      '<svg xmlns="http://www.w3.org/2000/svg"><image href="https://evil.example/track.png"/></svg>'
    )
  const externalUseSVG =
    'data:image/svg+xml;base64,' +
    toBase64(
      '<svg xmlns="http://www.w3.org/2000/svg"><use href="//evil.example/sprite.svg#a"/></svg>'
    )
  const styleImportSVG =
    'data:image/svg+xml;base64,' +
    toBase64(
      '<svg xmlns="http://www.w3.org/2000/svg"><style>@import url(https://evil.example/a.css);</style></svg>'
    )

  it.each([
    'https://[other-host.example.com/logo.png](https://other-host.example.com/logo.png)',
    'http://127.0.0.1:8080/admin',
    'http://169.254.169.254/latest/meta-data/',
    'http://10.0.0.5/logo.png',
    'http://192.168.1.1/logo.png',
    'http://[::1]/logo.png',
    'http://localhost/logo.png',
    'https://user:pass@upstream.example.com/logo.png',
    'https://upstream.example.com:8443/logo.png',
    'https://',
    'javascript:alert(1)',
    scriptSVG,
    onloadSVG,
    externalImgSVG,
    externalUseSVG,
    styleImportSVG,
    'data:image/png;base64,not-valid-base64!!!',
    'data:image/png;base64,' + 'A'.repeat(70000),
  ])('falls back to emblem for disallowed logo URL: %s', (logoUrl) => {
    const wrapper = mount(UpstreamSiteLogo, {
      props: {
        platform: 'sub2api',
        name: 'Site',
        baseUrl: 'https://upstream.example.com',
        logoUrl,
      },
    })
    expect(wrapper.attributes('data-upstream-site-logo-mode')).toBe('emblem')
    expect(wrapper.find('img').exists()).toBe(false)
  })
})
