import { mount } from '@vue/test-utils'
import { describe, expect, it } from 'vitest'

import UpstreamSiteLogo from '../UpstreamSiteLogo.vue'

describe('UpstreamSiteLogo URL sanitization', () => {
  const tinyPNG =
    'data:image/png;base64,iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAYAAAAfFcSJAAAADUlEQVR42mP8/5+hHgAHggJ/PchI7wAAAABJRU5ErkJggg=='

  it('renders same-origin public https URLs and valid small raster data URIs as image', () => {
    for (const url of ['https://upstream.example.com/logo.webp', tinyPNG]) {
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

  it.each([
    'https://other-host.example.com/logo.png',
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
    'data:image/svg+xml;base64,PHN2Zz48L3N2Zz4=',
    'data:image/png;base64,not-valid-base64!!!',
    'data:image/png;base64,' + 'A'.repeat(20000),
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
