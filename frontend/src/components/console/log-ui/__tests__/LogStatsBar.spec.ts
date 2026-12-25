import { mount } from '@vue/test-utils'
import { beforeAll, describe, expect, it } from 'vitest'

import LogStatsBar from '@/components/console/log-ui/LogStatsBar.vue'
import i18n, { loadMessageDomain, setLocale } from '@/i18n'

beforeAll(async () => {
  await loadMessageDomain('console')
  await setLocale('en')
})

describe('LogStatsBar', () => {
  it('renders Usage, RPM, and TPM stat chips and masks Usage when sensitiveVisible is false', async () => {
    const wrapper = mount(LogStatsBar, {
      props: {
        stats: { quota: '1000000', rpm: 12, tpm: 4500 },
        sensitiveVisible: true,
      },
      global: { plugins: [i18n] },
    })

    expect(wrapper.get('[data-log-stat="usage"]').text()).toContain('$2.00')
    expect(wrapper.get('[data-log-stat="rpm"]').text()).toContain('12')
    expect(wrapper.get('[data-log-stat="tpm"]').text()).toContain('4,500')

    await wrapper.setProps({ sensitiveVisible: false })
    expect(wrapper.get('[data-log-stat="usage"]').text()).toContain('••••')
    expect(wrapper.get('[data-log-stat="usage"]').text()).not.toContain('$2.00')
    wrapper.unmount()
  })

  it('renders nothing when stats are null and not loading', () => {
    const wrapper = mount(LogStatsBar, {
      props: { stats: null, loading: false },
      global: { plugins: [i18n] },
    })
    expect(wrapper.find('[data-log-stats-bar]').exists()).toBe(false)
    wrapper.unmount()
  })
})
