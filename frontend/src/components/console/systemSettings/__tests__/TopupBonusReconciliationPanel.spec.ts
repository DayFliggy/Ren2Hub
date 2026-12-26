import { ApiError } from '@/api/types'
import { describe, it, expect, vi, beforeEach } from 'vitest'
import { mount, flushPromises } from '@vue/test-utils'
import { createI18n } from 'vue-i18n'
import TopupBonusReconciliationPanel from '../TopupBonusReconciliationPanel.vue'
import { topupBonusApi } from '@/api/topupBonus'
import { topupBonusMessages } from '@/i18n/topupBonus'

vi.mock('@/api/topupBonus', () => ({
  topupBonusApi: {
    listReconciliation: vi.fn(),
    resolveReconciliation: vi.fn(),
  },
}))

const i18n = createI18n({
  legacy: false,
  locale: 'zh-CN',
  messages: topupBonusMessages,
})

describe('TopupBonusReconciliationPanel', () => {
  beforeEach(() => {
    vi.clearAllMocks()
  })

  it('renders and loads data', async () => {
    vi.mocked(topupBonusApi.listReconciliation).mockResolvedValue({
      items: [
        {
          id: 'test-id',
          user_id: 123,
          hour_utc: 1735171200,
          state: 'unknown',
          quota: 100,
          version: 1,
          resolved_by: 0,
          resolved_at: 0,
          evidence: '',
          original_quota: 100,
        },
      ],
      total: 1,
      page: 1,
      page_size: 20,
    })

    const wrapper = mount(TopupBonusReconciliationPanel, {
      global: { plugins: [i18n], stubs: { teleport: true } },
    })

    // Wait for onMounted
    await flushPromises()

    expect(topupBonusApi.listReconciliation).toHaveBeenCalled()
    expect(wrapper.text()).toContain('test-id')
    expect(wrapper.text()).toContain('123')
  })

  it.each([false, true])(
    'checks evidence and reloads on conflict (%s)',
    async (conflict) => {
      vi.mocked(topupBonusApi.listReconciliation).mockResolvedValue({
        items: [
          {
            id: 'test-id',
            user_id: 123,
            hour_utc: 1735171200,
            state: 'unknown',
            quota: 100,
            version: 1,
            resolved_by: 0,
            resolved_at: 0,
            evidence: '',
            original_quota: 100,
          },
        ],
        total: 1,
        page: 1,
        page_size: 20,
      })
      vi.mocked(topupBonusApi.resolveReconciliation).mockResolvedValue({
        id: 'test-id',
        user_id: 123,
        hour_utc: 1735171200,
        state: 'resolved',
        quota: 100,
        version: 2,
        resolved_by: 1,
        resolved_at: 1735171300,
        evidence: 'test evidence',
        original_quota: 100,
      })

      const wrapper = mount(TopupBonusReconciliationPanel, {
        global: { plugins: [i18n], stubs: { teleport: true } },
      })

      await flushPromises()

      if (conflict)
        vi.mocked(topupBonusApi.resolveReconciliation).mockRejectedValueOnce(
          new ApiError('conflict', { status: 409, code: 'conflict' })
        )
      await wrapper.get('[data-resolve]').trigger('click')
      wrapper.getComponent({ name: 'ConfirmDialog' }).vm.$emit('confirm')
      expect(topupBonusApi.resolveReconciliation).not.toHaveBeenCalled()
      await wrapper.get('[inputmode="numeric"]').setValue('100')

      // Fill form
      await wrapper.find('textarea').setValue('test evidence')
      wrapper.getComponent({ name: 'ConfirmDialog' }).vm.$emit('confirm')
      await flushPromises()

      expect(topupBonusApi.resolveReconciliation).toHaveBeenCalledWith(
        'test-id',
        expect.objectContaining({ evidence: 'test evidence' }),
        expect.anything()
      )
      expect(topupBonusApi.listReconciliation).toHaveBeenCalledTimes(2)
      expect(!!wrapper.emitted('resolved')).toBe(!conflict)
      if (conflict) expect(wrapper.get('[role=alert]').text()).toBeTruthy()
    }
  )
})
