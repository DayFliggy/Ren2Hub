import { createPinia, setActivePinia } from 'pinia'
import { flushPromises, mount, type VueWrapper } from '@vue/test-utils'
import { afterEach, beforeAll, beforeEach, expect, it, vi } from 'vitest'

import { api } from '@/api/client'
import { ApiError } from '@/api/types'
import type {
  UpstreamAccount,
  UpstreamBillingDetail,
  UpstreamBillingOverview,
} from '@/api/upstreams'
import { useToast } from '@/composables/useToast'
import i18n, { loadMessageDomain, setLocale } from '@/i18n'
import { useAuthStore } from '@/stores/auth'
import UpstreamBillingPanel from '../UpstreamBillingPanel.vue'
import fixture from '../../../../../tests/fixtures/native/upstreams.get.json'

const baseAccount = fixture.list.data[0] as unknown as UpstreamAccount
let wrapper: VueWrapper | null = null

interface DeferredCall {
  url: string
  params?: unknown
  signal?: AbortSignal
  resolve: (value: unknown) => void
  reject: (reason?: unknown) => void
}

function account(patch: Partial<UpstreamAccount> = {}): UpstreamAccount {
  return { ...structuredClone(baseAccount), ...patch }
}

function makeOverview(
  patch: Partial<UpstreamBillingOverview> = {}
): UpstreamBillingOverview {
  return {
    account_id: 4,
    currency: 'USD',
    syncing: false,
    last_sync_at: 1800000300,
    sync_error: '',
    balance: '9007199254740993.125',
    balance_at: 1800000300,
    days: [
      {
        day: '2026-12-25',
        actual_cost: '12.345678',
        expected_cost: '12.000000',
        difference: '0.345678',
        requests: 42,
        status: 'abnormal',
        billed: true,
        final: false,
        partial: true,
        reasons: ['unfinalized', 'price_ratio_mismatch'],
      },
      {
        day: '2026-12-24',
        actual_cost: '3.25',
        expected_cost: null,
        difference: null,
        requests: 10,
        status: 'unknown',
        billed: false,
        final: true,
        partial: false,
        reasons: [],
      },
    ],
    ...patch,
  }
}

function makeDetail(
  patch: Partial<UpstreamBillingDetail> = {}
): UpstreamBillingDetail {
  return {
    account_id: 4,
    day: '2026-12-25',
    currency: 'USD',
    final: false,
    partial: true,
    models: [
      {
        channel_id: 9,
        channel_name: 'NewAPI Relay',
        upstream_model: 'gpt-4o',
        site_model: 'gpt-4o-mini',
        upstream_requests: 42,
        site_requests: 40,
        actual_cost: '12.345678',
        expected_cost: '12.000000',
        difference: '0.345678',
        status: 'abnormal',
        reasons: ['request_count_mismatch', 'price_ratio_mismatch'],
      },
    ],
    ...patch,
  }
}

function signIn(permissions: Record<string, Record<string, boolean>> | null) {
  useAuthStore().persist({
    id: 1,
    username: 'operator',
    display_name: '',
    email: '',
    role: permissions ? 10 : 100,
    status: 1,
    quota: 0,
    used_quota: 0,
    request_count: 0,
    permissions: { admin_permissions: permissions ?? {} },
  })
}

beforeAll(async () => {
  await loadMessageDomain('console')
  await setLocale('zh-CN')
})

beforeEach(() => {
  setActivePinia(createPinia())
  useToast().toasts.splice(0)
})

afterEach(() => {
  wrapper?.unmount()
  wrapper = null
  vi.restoreAllMocks()
})

function mountPanel(acc: UpstreamAccount = account()) {
  wrapper = mount(UpstreamBillingPanel, {
    props: { account: acc },
    global: { plugins: [i18n] },
  })
  return wrapper
}

it('renders decimal totals, provisional flags, and daily detail without write access', async () => {
  signIn({ upstream: { read: true } })
  vi.spyOn(api, 'get').mockImplementation((url: string) => {
    if (url === '/api/admin/upstreams/4/billing')
      return Promise.resolve(makeOverview()) as never
    if (url === '/api/admin/upstreams/4/billing/detail')
      return Promise.resolve(makeDetail()) as never
    throw new Error(`Unexpected GET ${url}`)
  })

  const view = mountPanel()
  await flushPromises()

  expect(view.get('[data-upstream-billing-balance]').text()).toBe(
    '$9,007,199,254,740,993.125'
  )
  expect(view.get('[data-upstream-billing-actual-total]').text()).toBe(
    '$15.595678'
  )
  expect(view.get('[data-upstream-billing-expected-total]').text()).toBe(
    '$12.00'
  )
  expect(view.get('[data-upstream-billing-diff-total]').text()).toBe(
    '+$0.345678'
  )
  expect(view.get('[data-upstream-billing-provisional]').text()).toContain(
    '部分数据'
  )
  expect(view.get('[data-upstream-billing-provisional]').text()).toContain(
    '未封账'
  )
  expect(view.get('[data-upstream-billing-sync]').attributes()).toHaveProperty(
    'disabled'
  )

  const unknownRow = view.get('[data-upstream-billing-day="2026-12-24"]')
  expect(unknownRow.text()).toContain('无法核对')
  expect(unknownRow.text()).toContain('未出账')
  expect(unknownRow.get('[data-billing-expected]').text()).toBe('—')
  expect(unknownRow.get('[data-billing-diff]').text()).toBe('—')

  await view
    .get('[data-upstream-billing-inspect="2026-12-25"]')
    .trigger('click')
  await flushPromises()

  const detail = view.get('[data-upstream-billing-detail]')
  expect(detail.text()).toContain('NewAPI Relay')
  expect(detail.text()).toContain('gpt-4o')
  expect(detail.text()).toContain('gpt-4o-mini')
  expect(detail.text()).toContain('请求数不一致')
  expect(detail.text()).toContain('计价倍率差异')
  expect(detail.get('[data-upstream-billing-detail-hints]').text()).toContain(
    'partial'
  )

  await view.get('[data-upstream-billing-detail-close]').trigger('click')
  expect(view.find('[data-upstream-billing-detail]').exists()).toBe(false)
})

it('blocks requests when upstream:read is missing and cancels in-flight calls on permission revoke', async () => {
  signIn({ upstream: {} })
  const getSpy = vi.spyOn(api, 'get')
  const view = mountPanel()
  await flushPromises()
  expect(getSpy).not.toHaveBeenCalled()
  expect(view.find('[data-upstream-billing-no-read]').exists()).toBe(true)

  const pending: DeferredCall[] = []
  getSpy.mockImplementation(
    (url: string, params?: unknown, config?: { signal?: AbortSignal }) =>
      new Promise((resolve, reject) => {
        pending.push({ url, params, signal: config?.signal, resolve, reject })
      }) as never
  )

  signIn({ upstream: { read: true } })
  await flushPromises()
  expect(pending).toHaveLength(1)
  expect(view.find('[data-upstream-billing-loading]').exists()).toBe(true)

  // Revoke read before response returns: signal aborts and late response is ignored.
  signIn({ upstream: {} })
  await flushPromises()
  expect(pending[0]!.signal?.aborted).toBe(true)
  pending[0]!.resolve(makeOverview())
  await flushPromises()
  expect(view.find('[data-upstream-billing-no-read]').exists()).toBe(true)
  expect(view.find('[data-upstream-billing-days]').exists()).toBe(false)
})

it('drops stale overview and detail responses when switching accounts', async () => {
  signIn({ upstream: { read: true, write: true } })
  const pending: DeferredCall[] = []
  vi.spyOn(api, 'get').mockImplementation(
    (url: string, params?: unknown, config?: { signal?: AbortSignal }) =>
      new Promise((resolve, reject) => {
        pending.push({ url, params, signal: config?.signal, resolve, reject })
      }) as never
  )

  const view = mountPanel(account({ id: 4 }))
  await flushPromises()
  expect(pending).toHaveLength(1)

  await view.setProps({ account: account({ id: 7, name: 'Site B' }) })
  await flushPromises()
  expect(pending[0]!.signal?.aborted).toBe(true)
  expect(pending).toHaveLength(2)
  expect(pending[1]!.url).toBe('/api/admin/upstreams/7/billing')

  // Late response from account 4 must not overwrite account 7.
  pending[0]!.resolve(makeOverview({ account_id: 4, balance: '999.00' }))
  await flushPromises()
  expect(view.find('[data-upstream-billing-balance]').exists()).toBe(false)

  pending[1]!.resolve(
    makeOverview({
      account_id: 7,
      balance: '12.50',
      days: [],
    })
  )
  await flushPromises()
  expect(view.get('[data-upstream-billing-balance]').text()).toBe('$12.50')
  expect(view.find('[data-upstream-billing-empty]').exists()).toBe(true)
})

it('triggers manual sync with upstream:write and shows syncing/error banners', async () => {
  signIn({ upstream: { read: true, write: true } })
  let overviewCalls = 0
  vi.spyOn(api, 'get').mockImplementation(() => {
    overviewCalls += 1
    return Promise.resolve(
      makeOverview({
        syncing: overviewCalls > 1,
        sync_error: 'upstream_timeout',
        days: [],
      })
    ) as never
  })
  const postSpy = vi
    .spyOn(api, 'post')
    .mockResolvedValueOnce({ task_id: 'sync-1', created: true } as never)

  const view = mountPanel()
  await flushPromises()
  expect(view.get('[data-upstream-billing-sync-error]').text()).toContain(
    '上游响应超时'
  )

  const syncBtn = view.get('[data-upstream-billing-sync]')
  expect(syncBtn.attributes('disabled')).toBeUndefined()
  await syncBtn.trigger('click')
  await flushPromises()

  expect(postSpy).toHaveBeenCalledWith(
    '/api/admin/upstreams/4/billing/sync',
    undefined,
    expect.anything()
  )
  expect(useToast().toasts.map((item) => item.message)).toContain(
    i18n.global.t('upstreams.billing.syncStarted')
  )
  expect(view.find('[data-upstream-billing-syncing]').exists()).toBe(true)
})

it('shows error state with retry when overview or detail fails', async () => {
  signIn({ upstream: { read: true } })
  let failOverview = true
  let failDetail = true
  vi.spyOn(api, 'get').mockImplementation((url: string) => {
    if (url.endsWith('/billing')) {
      if (failOverview)
        return Promise.reject(
          new ApiError('down', { status: 502, code: 'upstream_unreachable' })
        ) as never
      return Promise.resolve(makeOverview()) as never
    }
    if (failDetail)
      return Promise.reject(
        new ApiError('timeout', { status: 504, code: 'upstream_timeout' })
      ) as never
    return Promise.resolve(makeDetail({ models: [] })) as never
  })

  const view = mountPanel()
  await flushPromises()
  expect(view.get('[data-upstream-billing-error]').text()).toContain(
    '无法连接上游'
  )

  failOverview = false
  await view.get('[data-upstream-billing-retry]').trigger('click')
  await flushPromises()
  expect(view.find('[data-upstream-billing-days]').exists()).toBe(true)

  await view
    .get('[data-upstream-billing-inspect="2026-12-25"]')
    .trigger('click')
  await flushPromises()
  expect(view.get('[data-upstream-billing-detail-error]').text()).toContain(
    '上游响应超时'
  )

  failDetail = false
  await view.get('[data-upstream-billing-detail-retry]').trigger('click')
  await flushPromises()
  expect(view.find('[data-upstream-billing-detail-empty]').exists()).toBe(true)
})

it('cancels hidden day details when filtering the ledger to issues', async () => {
  signIn(null)
  const overview = makeOverview()
  overview.days[0]!.status = 'ok'
  let request: AbortSignal | undefined
  vi.spyOn(api, 'get').mockImplementation(
    (url: string, _params?: unknown, config?: { signal?: AbortSignal }) => {
      if (url.endsWith('/billing')) return Promise.resolve(overview) as never
      if (!url.endsWith('/detail')) throw new Error('Unexpected endpoint')
      request = config?.signal
      return new Promise(() => {}) as never
    }
  )
  const view = mountPanel()
  await flushPromises()
  await view
    .get('[data-upstream-billing-inspect="2026-12-25"]')
    .trigger('click')
  expect(request?.aborted).toBe(false)
  await view.get('[data-upstream-billing-issues-only]').trigger('click')
  expect(view.find('[data-upstream-billing-day="2026-12-25"]').exists()).toBe(
    false
  )
  expect(view.find('[data-upstream-billing-day="2026-12-24"]').exists()).toBe(
    true
  )
  expect(request?.aborted).toBe(true)
  expect(view.find('[data-upstream-billing-detail]').exists()).toBe(false)
})
