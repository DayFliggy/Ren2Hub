import { flushPromises, mount } from '@vue/test-utils'
import { createI18n } from 'vue-i18n'
import { beforeEach, describe, expect, it, vi } from 'vitest'

import ModelSquareOrderDialog from '@/components/admin/ModelSquareOrderDialog.vue'
import type {
  ModelSquareOrderConfig,
  ModelSquareUsage,
} from '@/api/adminManagement'

const apiMocks = vi.hoisted(() => ({
  getModelSquareOrder: vi.fn(),
  saveModelSquareOrder: vi.fn(),
  squareUsage: vi.fn(),
}))

const toastMocks = vi.hoisted(() => ({
  success: vi.fn(),
  error: vi.fn(),
}))

vi.mock('@/api/adminManagement', async () => {
  const actual = await vi.importActual<typeof import('@/api/adminManagement')>(
    '@/api/adminManagement'
  )
  return {
    ...actual,
    metadataApi: {
      ...actual.metadataApi,
      ...apiMocks,
    },
  }
})

vi.mock('@/composables/useToast', () => ({
  useToast: () => toastMocks,
}))

const sampleUsage: ModelSquareUsage[] = [
  { model_name: 'alpha', requests: 10, tokens: 500 },
  { model_name: 'beta', requests: 50, tokens: 200 },
  { model_name: 'gamma', requests: 20, tokens: 900 },
]

function mountDialog(open: boolean) {
  return mount(ModelSquareOrderDialog, {
    props: { open },
    global: {
      plugins: [
        createI18n({ legacy: false, locale: 'en', messages: { en: {} } }),
      ],
      stubs: {
        ConsoleModal: {
          props: ['open', 'title'],
          template:
            '<div v-if="open" data-modal-open><slot /><slot name="footer" /></div>',
        },
      },
    },
  })
}

beforeEach(() => {
  vi.clearAllMocks()
  apiMocks.getModelSquareOrder.mockResolvedValue({
    sort_mode: 'manual',
    sort_metric: 'tokens',
    sort_days: 7,
    sort_models: ['gamma'],
  } satisfies ModelSquareOrderConfig)
  apiMocks.squareUsage.mockResolvedValue(sampleUsage)
  apiMocks.saveModelSquareOrder.mockResolvedValue(undefined)
})

describe('ModelSquareOrderDialog', () => {
  it('defers option and usage fetches until opened and disables editing until options load', async () => {
    let resolveOptions!: (value: ModelSquareOrderConfig) => void
    apiMocks.getModelSquareOrder.mockReturnValue(
      new Promise<ModelSquareOrderConfig>((resolve) => {
        resolveOptions = resolve
      })
    )

    const wrapper = mountDialog(false)
    await flushPromises()
    expect(apiMocks.getModelSquareOrder).not.toHaveBeenCalled()
    expect(apiMocks.squareUsage).not.toHaveBeenCalled()

    await wrapper.setProps({ open: true })
    expect(apiMocks.getModelSquareOrder).toHaveBeenCalledTimes(1)
    const fieldset = wrapper.find<HTMLFieldSetElement>('[data-order-fieldset]')
    expect(fieldset.element.disabled).toBe(true)

    resolveOptions({
      sort_mode: 'mixed',
      sort_metric: 'requests',
      sort_days: 30,
      sort_models: ['gamma'],
    })
    await flushPromises()

    expect(fieldset.element.disabled).toBe(false)
    expect(apiMocks.squareUsage).toHaveBeenCalledWith(
      30,
      expect.any(AbortSignal)
    )
    const previewNames = wrapper
      .findAll('[data-order-preview-list] .order-name')
      .map((node) => node.text())
    // gamma is pinned first, then beta (50 req) > alpha (10 req).
    expect(previewNames).toEqual(['gamma', 'beta', 'alpha'])
  })

  it('reorders manual models and saves the updated configuration', async () => {
    const wrapper = mountDialog(true)
    await flushPromises()

    // Add beta via suggestion chip.
    const betaChip = wrapper
      .findAll('.order-suggestion-chip')
      .find((btn) => btn.text().includes('beta'))
    expect(betaChip).toBeDefined()
    await betaChip!.trigger('click')

    // Move beta up before gamma.
    const moveUpBeta = wrapper.find('button[aria-label="Move beta up"]')
    await moveUpBeta.trigger('click')

    const selectedNames = wrapper
      .findAll('[data-order-selected-list] .order-name')
      .map((node) => node.text())
    expect(selectedNames).toEqual(['beta', 'gamma'])

    const saveBtn = wrapper
      .findAll('button')
      .find((btn) => btn.text().trim() === 'Save')
    await saveBtn!.trigger('click')
    await flushPromises()

    expect(apiMocks.saveModelSquareOrder).toHaveBeenCalledWith(
      {
        sort_mode: 'manual',
        sort_metric: 'tokens',
        sort_days: 7,
        sort_models: ['beta', 'gamma'],
      },
      {
        sort_mode: 'manual',
        sort_metric: 'tokens',
        sort_days: 7,
        sort_models: ['gamma'],
      }
    )
    expect(toastMocks.success).toHaveBeenCalledTimes(1)
    expect(wrapper.emitted('close')).toHaveLength(1)
  })

  it('refetches usage when period changes and ignores failed save without closing', async () => {
    apiMocks.saveModelSquareOrder.mockRejectedValueOnce(new Error('disk full'))
    const wrapper = mountDialog(true)
    await flushPromises()

    // Switch to usage mode.
    const usageRadio = wrapper
      .findAll('[role="radio"]')
      .find((btn) => btn.text().trim() === 'Most used')
    await usageRadio!.trigger('click')

    // Switch period to 1 day.
    const day1Radio = wrapper
      .findAll('[role="radio"]')
      .find((btn) => btn.text().trim() === 'Last 1 day')
    await day1Radio!.trigger('click')
    await flushPromises()

    expect(apiMocks.squareUsage).toHaveBeenLastCalledWith(
      1,
      expect.any(AbortSignal)
    )

    const saveBtn = wrapper
      .findAll('button')
      .find((btn) => btn.text().trim() === 'Save')
    await saveBtn!.trigger('click')
    await flushPromises()

    expect(wrapper.emitted('close')).toBeUndefined()
    expect(wrapper.text()).toContain('disk full')
  })
})
