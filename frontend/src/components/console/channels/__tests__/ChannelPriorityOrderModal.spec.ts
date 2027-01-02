import { flushPromises, mount, type VueWrapper } from '@vue/test-utils'
import { afterEach, beforeAll, describe, expect, it, vi } from 'vitest'

import { api } from '@/api/client'
import { ApiError } from '@/api/types'
import ChannelPriorityOrderModal from '@/components/console/channels/ChannelPriorityOrderModal.vue'
import i18n, { loadMessageDomain, setLocale } from '@/i18n'
import type { AdminChannel } from '@/types/console'

const channels: AdminChannel[] = [
  {
    id: 1,
    name: 'Alpha',
    type: 1,
    status: 1,
    priority: 10,
    weight: 0,
    in_flight: 0,
    max_concurrency: 0,
    lab: { id: 'openai', name: 'OpenAI', source: 'vendor' },
    channel_ratio: '1',
    used_quota: 0,
    balance: 0,
    response_time: 0,
    test_time: 0,
    base_url: '',
    models: 'gpt-4o',
    model_mapping: '',
  },
  {
    id: 2,
    name: 'Beta',
    type: 1,
    status: 1,
    priority: 5,
    weight: 0,
    in_flight: 0,
    max_concurrency: 0,
    lab: { id: 'openai', name: 'OpenAI', source: 'vendor' },
    channel_ratio: '1',
    used_quota: 0,
    balance: 0,
    response_time: 0,
    test_time: 0,
    base_url: '',
    models: 'gpt-4o',
    model_mapping: '',
  },
]

let mounted: VueWrapper[] = []

beforeAll(async () => {
  await loadMessageDomain('console')
  await setLocale('en')
})

afterEach(() => {
  mounted.forEach((wrapper) => wrapper.unmount())
  mounted = []
  document.body.innerHTML = ''
  vi.restoreAllMocks()
})

function renderModal(
  overrides: { canWrite?: boolean; canMutate?: boolean } = {}
) {
  const wrapper = mount(ChannelPriorityOrderModal, {
    attachTo: document.body,
    props: {
      open: true,
      channels,
      canWrite: overrides.canWrite ?? true,
      canMutate: overrides.canMutate ?? true,
    },
    global: { plugins: [i18n] },
  })
  mounted.push(wrapper)
  return wrapper
}

describe('ChannelPriorityOrderModal', () => {
  it('loads full priority order in descending order, previews and applies move', async () => {
    vi.spyOn(api, 'get').mockResolvedValue({
      revision: 'rev-1',
      items: [
        { id: 2, priority: 5 },
        { id: 1, priority: 10 },
      ],
      changes: [],
    })
    const post = vi
      .spyOn(api, 'post')
      .mockResolvedValueOnce({
        revision: 'rev-1',
        items: [
          { id: 2, priority: 20 },
          { id: 1, priority: 10 },
        ],
        changes: [{ id: 2, previous: 5, priority: 20 }],
      })
      .mockResolvedValueOnce({
        revision: 'rev-2',
        items: [
          { id: 2, priority: 20 },
          { id: 1, priority: 10 },
        ],
        changes: [{ id: 2, previous: 5, priority: 20 }],
      })

    const wrapper = renderModal()
    await flushPromises()

    const items = Array.from(
      document.body.querySelectorAll('[data-priority-item]')
    ).map((el) => el.getAttribute('data-priority-item'))
    expect(items).toEqual(['1', '2'])

    const upBtn = document.body.querySelector(
      '[data-priority-up="2"]'
    ) as HTMLButtonElement
    upBtn.click()
    await flushPromises()

    expect(post).toHaveBeenNthCalledWith(
      1,
      '/api/channel/priority/reorder',
      {
        revision: 'rev-1',
        id: 2,
        target_id: 1,
        position: 'before',
        preview: true,
      },
      { signal: expect.any(AbortSignal) }
    )
    expect(document.body.querySelector('[data-priority-preview]')).toBeTruthy()

    const confirmBtn = document.body.querySelector(
      '[data-priority-preview-confirm]'
    ) as HTMLButtonElement
    confirmBtn.click()
    await flushPromises()

    expect(post).toHaveBeenNthCalledWith(
      2,
      '/api/channel/priority/reorder',
      {
        revision: 'rev-1',
        id: 2,
        target_id: 1,
        position: 'before',
        preview: false,
      },
      { signal: undefined }
    )
    expect(wrapper.emitted('reordered')).toHaveLength(1)
  })

  it('shows conflict banner without auto-replaying on revision conflict', async () => {
    const get = vi.spyOn(api, 'get').mockResolvedValue({
      revision: 'rev-1',
      items: [
        { id: 1, priority: 10 },
        { id: 2, priority: 5 },
      ],
      changes: [],
    })
    const post = vi.spyOn(api, 'post').mockRejectedValueOnce(
      new ApiError('Channel priorities changed. Refresh and try again.', {
        status: 409,
        code: 'CHANNEL_PRIORITY_CONFLICT',
      })
    )

    renderModal()
    await flushPromises()

    const sameBtn = document.body.querySelector(
      '[data-priority-same="2"]'
    ) as HTMLButtonElement
    sameBtn.click()
    await flushPromises()

    expect(post).toHaveBeenCalledTimes(1)
    expect(document.body.querySelector('[data-priority-conflict]')).toBeTruthy()

    const refreshBtn = document.body.querySelector(
      '[data-priority-conflict-refresh]'
    ) as HTMLButtonElement
    refreshBtn.click()
    await flushPromises()

    expect(get).toHaveBeenCalledTimes(2)
    expect(post).toHaveBeenCalledTimes(1)
  })

  it('supports keyboard ArrowUp/ArrowDown reorder and preview cancel', async () => {
    vi.spyOn(api, 'get').mockResolvedValue({
      revision: 'rev-1',
      items: [
        { id: 1, priority: 10 },
        { id: 2, priority: 5 },
      ],
      changes: [],
    })
    const post = vi.spyOn(api, 'post').mockResolvedValueOnce({
      revision: 'rev-1',
      items: [
        { id: 2, priority: 20 },
        { id: 1, priority: 10 },
      ],
      changes: [{ id: 2, previous: 5, priority: 20 }],
    })

    renderModal()
    await flushPromises()

    const secondRow = document.body.querySelector(
      '[data-priority-item="2"]'
    ) as HTMLLIElement
    secondRow.dispatchEvent(
      new KeyboardEvent('keydown', { key: 'ArrowUp', bubbles: true })
    )
    await flushPromises()

    expect(post).toHaveBeenCalledWith(
      '/api/channel/priority/reorder',
      {
        revision: 'rev-1',
        id: 2,
        target_id: 1,
        position: 'before',
        preview: true,
      },
      { signal: expect.any(AbortSignal) }
    )
    expect(document.body.querySelector('[data-priority-preview]')).toBeTruthy()

    const cancelBtn = document.body.querySelector(
      '[data-priority-preview-cancel]'
    ) as HTMLButtonElement
    cancelBtn.click()
    await flushPromises()

    expect(document.body.querySelector('[data-priority-preview]')).toBeNull()
    expect(post).toHaveBeenCalledTimes(1)
  })

  it('supports drag-and-drop reorder preview and commit', async () => {
    vi.spyOn(api, 'get').mockResolvedValue({
      revision: 'rev-1',
      items: [
        { id: 1, priority: 10 },
        { id: 2, priority: 5 },
      ],
      changes: [],
    })
    const post = vi
      .spyOn(api, 'post')
      .mockResolvedValueOnce({
        revision: 'rev-1',
        items: [
          { id: 2, priority: 20 },
          { id: 1, priority: 10 },
        ],
        changes: [{ id: 2, previous: 5, priority: 20 }],
      })
      .mockResolvedValueOnce({
        revision: 'rev-2',
        items: [
          { id: 2, priority: 20 },
          { id: 1, priority: 10 },
        ],
        changes: [{ id: 2, previous: 5, priority: 20 }],
      })

    const wrapper = renderModal()
    await flushPromises()

    const sourceRow = document.body.querySelector(
      '[data-priority-item="2"]'
    ) as HTMLLIElement
    const targetRow = document.body.querySelector(
      '[data-priority-item="1"]'
    ) as HTMLLIElement
    vi.spyOn(targetRow, 'getBoundingClientRect').mockReturnValue({
      top: 0,
      height: 60,
      bottom: 60,
      left: 0,
      right: 200,
      width: 200,
      x: 0,
      y: 0,
      toJSON: () => ({}),
    })

    sourceRow.dispatchEvent(new Event('dragstart', { bubbles: true }))
    const dragOver = new MouseEvent('dragover', {
      bubbles: true,
      cancelable: true,
      clientY: 5,
    })
    targetRow.dispatchEvent(dragOver)
    targetRow.dispatchEvent(
      new Event('drop', { bubbles: true, cancelable: true })
    )
    await flushPromises()

    expect(post).toHaveBeenNthCalledWith(
      1,
      '/api/channel/priority/reorder',
      {
        revision: 'rev-1',
        id: 2,
        target_id: 1,
        position: 'before',
        preview: true,
      },
      { signal: expect.any(AbortSignal) }
    )

    const confirmBtn = document.body.querySelector(
      '[data-priority-preview-confirm]'
    ) as HTMLButtonElement
    confirmBtn.click()
    await flushPromises()

    expect(post).toHaveBeenNthCalledWith(
      2,
      '/api/channel/priority/reorder',
      {
        revision: 'rev-1',
        id: 2,
        target_id: 1,
        position: 'before',
        preview: false,
      },
      { signal: undefined }
    )
    expect(wrapper.emitted('reordered')).toHaveLength(1)
  })

  it('disables editing controls when read-only (canWrite=false)', async () => {
    vi.spyOn(api, 'get').mockResolvedValue({
      revision: 'rev-1',
      items: [
        { id: 1, priority: 10 },
        { id: 2, priority: 5 },
      ],
      changes: [],
    })
    const post = vi.spyOn(api, 'post')

    renderModal({ canWrite: false, canMutate: true })
    await flushPromises()

    expect(document.body.querySelector('[data-priority-up="2"]')).toBeNull()
    const secondRow = document.body.querySelector(
      '[data-priority-item="2"]'
    ) as HTMLLIElement
    expect(secondRow.getAttribute('draggable')).toBe('false')
    secondRow.dispatchEvent(
      new KeyboardEvent('keydown', { key: 'ArrowUp', bubbles: true })
    )
    await flushPromises()
    expect(post).not.toHaveBeenCalled()
  })

  it('ignores late preview response after refresh and keeps refreshed state', async () => {
    vi.spyOn(api, 'get')
      .mockResolvedValueOnce({
        revision: 'rev-1',
        items: [
          { id: 1, priority: 10 },
          { id: 2, priority: 5 },
        ],
        changes: [],
      })
      .mockResolvedValueOnce({
        revision: 'rev-2',
        items: [
          { id: 2, priority: 30 },
          { id: 1, priority: 10 },
        ],
        changes: [],
      })

    let resolvePreview!: (value: unknown) => void
    vi.spyOn(api, 'post').mockImplementationOnce(
      () =>
        new Promise((resolve) => {
          resolvePreview = resolve
        })
    )

    renderModal()
    await flushPromises()

    const upBtn = document.body.querySelector(
      '[data-priority-up="2"]'
    ) as HTMLButtonElement
    upBtn.click()
    await flushPromises()

    const refreshBtn = document.body.querySelector(
      '[data-priority-refresh]'
    ) as HTMLButtonElement
    refreshBtn.click()
    await flushPromises()

    resolvePreview({
      revision: 'rev-1',
      items: [
        { id: 2, priority: 20 },
        { id: 1, priority: 10 },
      ],
      changes: [{ id: 2, previous: 5, priority: 20 }],
    })
    await flushPromises()

    expect(document.body.querySelector('[data-priority-preview]')).toBeNull()
    const items = Array.from(
      document.body.querySelectorAll('[data-priority-item]')
    ).map((el) => el.getAttribute('data-priority-item'))
    expect(items).toEqual(['2', '1'])
  })

  it('ignores late commit response after close and reopen, and blocks duplicate submit while committing', async () => {
    vi.spyOn(api, 'get')
      .mockResolvedValueOnce({
        revision: 'rev-1',
        items: [
          { id: 1, priority: 10 },
          { id: 2, priority: 5 },
        ],
        changes: [],
      })
      .mockResolvedValueOnce({
        revision: 'rev-3',
        items: [
          { id: 1, priority: 10 },
          { id: 2, priority: 5 },
        ],
        changes: [],
      })

    let resolveCommit!: (value: unknown) => void
    const post = vi
      .spyOn(api, 'post')
      .mockResolvedValueOnce({
        revision: 'rev-1',
        items: [
          { id: 2, priority: 20 },
          { id: 1, priority: 10 },
        ],
        changes: [{ id: 2, previous: 5, priority: 20 }],
      })
      .mockImplementationOnce(
        () =>
          new Promise((resolve) => {
            resolveCommit = resolve
          })
      )

    const wrapper = renderModal()
    await flushPromises()

    const upBtn = document.body.querySelector(
      '[data-priority-up="2"]'
    ) as HTMLButtonElement
    upBtn.click()
    await flushPromises()

    const confirmBtn = document.body.querySelector(
      '[data-priority-preview-confirm]'
    ) as HTMLButtonElement
    confirmBtn.click()
    confirmBtn.click()
    await flushPromises()
    expect(post).toHaveBeenCalledTimes(2)

    await wrapper.setProps({ open: false })
    await wrapper.setProps({ open: true })
    await flushPromises()

    resolveCommit({
      revision: 'rev-2',
      items: [
        { id: 2, priority: 20 },
        { id: 1, priority: 10 },
      ],
      changes: [{ id: 2, previous: 5, priority: 20 }],
    })
    await flushPromises()

    expect(wrapper.emitted('reordered')).toBeUndefined()
    const items = Array.from(
      document.body.querySelectorAll('[data-priority-item]')
    ).map((el) => el.getAttribute('data-priority-item'))
    expect(items).toEqual(['1', '2'])
  })
})
