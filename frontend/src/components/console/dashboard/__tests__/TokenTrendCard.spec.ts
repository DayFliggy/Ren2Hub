import { beforeAll, expect, it, vi } from 'vitest'
import { mount } from '@vue/test-utils'
import TokenTrendCard from '../TokenTrendCard.vue'
import { useEChart, type OptionBuilder } from '@/charts/useEChart'
import { chartPalette } from '@/charts/palette'
import i18n, { loadMessageDomain, setLocale } from '@/i18n'
vi.mock('@/charts/useEChart', () => ({ useEChart: vi.fn() }))
beforeAll(async () => {
  await loadMessageDomain('console')
  setLocale('en')
})
it('reads the average hit rate as a placeholder instead of inferring one', () => {
  const wrapper = mount(TokenTrendCard, {
    props: {
      points: [
        { date: '2026-10-18', total: 150, cache_create: 0, cache_read: 25 },
      ],
    },
    global: { plugins: [i18n] },
  })
  expect(wrapper.text()).toContain('Avg hit')
  // quota_data has no input/output split, so no rate can be derived from it.
  expect(wrapper.get('[data-avg-hit-rate]').text()).toBe('—')
  expect(wrapper.text()).not.toContain('%')
  wrapper.unmount()
})

it('shows a skipped-window reason instead of a zero-value chart', async () => {
  const wrapper = mount(TokenTrendCard, {
    props: { points: [], unavailableReason: 'Log range exceeded' },
    global: { plugins: [i18n] },
  })

  expect(wrapper.get('[data-token-trend-unavailable]').text()).toContain(
    'Log range exceeded'
  )
  expect(wrapper.find('[role="img"]').exists()).toBe(false)
  await wrapper.setProps({ unavailableReason: null })
  expect(wrapper.find('[data-token-trend-unavailable]').exists()).toBe(false)
  expect(wrapper.find('[role="img"]').exists()).toBe(true)
  wrapper.unmount()
})

it('uses a scrollable single-line legend with enough top grid padding to clear y-axis labels', () => {
  vi.mocked(useEChart).mockClear()
  const wrapper = mount(TokenTrendCard, {
    props: {
      points: [
        { date: '2026-10-18', total: 150, cache_create: 10, cache_read: 25 },
      ],
    },
    global: { plugins: [i18n] },
  })
  const buildOption = vi.mocked(useEChart).mock.calls[0]?.[1] as OptionBuilder
  expect(buildOption).toBeTypeOf('function')
  const option = buildOption(chartPalette(), 2) as {
    grid: { top: number }
    legend: { type?: string }
  }
  expect(option.legend.type).toBe('scroll')
  expect(option.grid.top).toBeGreaterThanOrEqual(68)
  wrapper.unmount()
})

it('computes total-weighted cache hit rate when input_tokens are measured', () => {
  const wrapper = mount(TokenTrendCard, {
    props: {
      points: [
        {
          date: '2026-10-18',
          total: 100,
          cache_create: 0,
          cache_read: 10,
          input_tokens: 10,
          cache_rate_read_tokens: 10,
        },
        {
          date: '2026-10-19',
          total: 200,
          cache_create: 0,
          cache_read: 0,
          input_tokens: 90,
          cache_rate_read_tokens: 0,
        },
      ],
    },
    global: { plugins: [i18n] },
  })
  expect(wrapper.get('[data-avg-hit-rate]').text()).toBe('10.0%')
  wrapper.unmount()
})
