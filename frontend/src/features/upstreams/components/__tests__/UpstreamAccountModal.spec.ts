import { flushPromises, mount, type VueWrapper } from '@vue/test-utils'
import { afterEach, beforeAll, expect, it, vi } from 'vitest'

import { api } from '@/api/client'
import { parseUpstreamAccount } from '@/api/upstreams'
import i18n, { loadMessageDomain, setLocale } from '@/i18n'
import fixture from '../../../../../tests/fixtures/native/upstreams.get.json'
import UpstreamAccountModal from '../UpstreamAccountModal.vue'

const legacy = {
  platform: 'newapi',
  version: 'v0.0.0',
  site_name: 'Legacy',
  captcha_enabled: false,
  turnstile_enabled: false,
  password_login_available: true,
  legacy_newapi: true,
}
const url = 'https://legacy.example.invalid'
const root = '/api/admin/upstreams'
let view: VueWrapper

beforeAll(async () => {
  await loadMessageDomain('console')
  await setLocale('zh-CN')
})

afterEach(() => {
  view?.unmount()
  vi.restoreAllMocks()
})

function open(mode: 'create' | 'reauth' = 'create') {
  view = mount(UpstreamAccountModal, {
    props: {
      mode,
      account:
        mode === 'reauth' ? parseUpstreamAccount(fixture.detail.data) : null,
    },
    global: {
      plugins: [i18n],
      stubs: {
        ConsoleModal: { template: '<div><slot /><slot name="footer" /></div>' },
        ConfirmDialog: true,
      },
    },
  })
  return vi.spyOn(api, 'post')
}

const input = (name: string) =>
  view.get<HTMLInputElement>('[name="upstream-' + name + '"]')
const choose = async (name: string) => {
  const option = view.findAll('[role="radio"]').find((el) => el.text() === name)
  expect(option).toBeDefined()
  await option!.trigger('click')
}
async function click(action: string) {
  await view.get('[data-upstream-' + action + ']').trigger('click')
  await flushPromises()
}

it.each([true, false])(
  'uses an explicit ID lookup (2FA %s) before importing the existing key',
  async (twoFactor) => {
    const post = open().mockResolvedValueOnce(legacy)
    await input('base-url').setValue(url)
    await click('probe')
    expect(input('name').element.value).toBe('Legacy')
    expect(input('user-id').element.value).toBe('')
    await input('token').setValue('fixture')
    await click('lookup')
    expect(view.text()).toContain(url)
    await input('username').setValue('test')
    await input('password').setValue('synthetic')
    if (twoFactor) post.mockResolvedValueOnce({ challenge: 'step' })
    post.mockResolvedValueOnce({ legacy_user_id: 42 })
    await click('submit')
    expect(post.mock.calls[1]?.[1]).toEqual({
      platform: 'newapi',
      base_url: url,
      name: 'Legacy',
      legacy_login: true,
      username: 'test',
      password: 'synthetic',
    })
    if (twoFactor) {
      await input('totp').setValue('000042')
      await click('submit')
      expect(post).toHaveBeenLastCalledWith(
        root + '/auth/verify',
        { challenge: 'step', code: '000042' },
        expect.anything()
      )
    }
    expect(view.emitted('done')).toBeUndefined()
    expect(input('user-id').element.value).toBe('42')
    expect(view.find('[name="upstream-password"]').exists()).toBe(false)
    post.mockResolvedValueOnce({ account_id: 4 })
    await click('submit')
    expect(post).toHaveBeenLastCalledWith(
      root + '/auth',
      {
        base_url: url,
        platform: 'newapi',
        name: 'Legacy',
        legacy_user_id: 42,
        pat: 'fixture',
      },
      expect.anything()
    )
    expect(view.emitted('done')).toHaveLength(1)
  }
)

it('validates the manual ID and reauthorizes against the stored endpoint', async () => {
  const post = open('reauth').mockResolvedValueOnce({ account_id: 4 })
  await choose('旧版密钥')
  await input('token').setValue('fixture')
  for (const id of ['0', '-2', '42.5', '1e3', '9007199254740992']) {
    await input('user-id').setValue(id)
    await click('submit')
    expect(view.get('[role="alert"]').text()).toContain('用户 ID')
  }
  expect(post).not.toHaveBeenCalled()
  await input('user-id').setValue(' 42 ')
  await click('submit')
  expect(post.mock.calls[0]?.[1]).toEqual({
    account_id: 4,
    legacy_user_id: 42,
    pat: 'fixture',
  })
})

it('cancels an in-flight authorization when the dialog is removed', async () => {
  let finish!: (data: unknown) => void
  const post = open('reauth').mockImplementationOnce(
    () =>
      new Promise((resolve) => {
        finish = resolve
      })
  )
  await choose('旧版密钥')
  await input('user-id').setValue('42')
  await input('token').setValue('fixture')
  await click('submit')
  const signal = post.mock.calls[0]?.[2]?.signal
  view.unmount()
  finish({ account_id: 4 })
  await flushPromises()
  expect(signal?.aborted).toBe(true)
  expect(view.emitted('done')).toBeUndefined()
})

it('discards stale probes and clears credentials on connection and method changes', async () => {
  let resolve!: (data: unknown) => void
  const post = open().mockImplementationOnce(
    () =>
      new Promise((done) => {
        resolve = done
      })
  )
  await input('base-url').setValue(url)
  await input('password').setValue('fixture')
  await click('probe')
  await input('base-url').setValue('http://other.example.invalid')
  resolve(legacy)
  await flushPromises()
  expect(input('password').element.value).toBe('')
  expect(input('name').element.value).toBe('')
  await choose('旧版密钥')
  expect(view.find('[data-upstream-lookup]').exists()).toBe(false)
  await input('token').setValue('fixture')
  await choose('导入 PAT')
  expect(input('token').element.value).toBe('')
  await choose('Sub2API')
  expect(view.text()).not.toContain('旧版密钥')
  expect(post).toHaveBeenCalledTimes(1)
})
