import { flushPromises, mount } from '@vue/test-utils'
import { createPinia, setActivePinia } from 'pinia'
import { beforeEach, describe, expect, it, vi } from 'vitest'
import { defineComponent } from 'vue'

const route = vi.hoisted(() => ({ query: { aff: 'INVALID' } }))
const replace = vi.hoisted(() => vi.fn())
const validateAffiliate = vi.hoisted(() => vi.fn())
const register = vi.hoisted(() => vi.fn())
const sendVerification = vi.hoisted(() => vi.fn())
const turnstileReset = vi.hoisted(() => vi.fn())

vi.mock('vue-router', async () => {
  const actual =
    await vi.importActual<typeof import('vue-router')>('vue-router')
  return {
    ...actual,
    useRoute: () => route,
    useRouter: () => ({ replace }),
  }
})
vi.mock('@/api/auth', () => ({
  authApi: {
    register,
    sendVerification,
    validateAffiliate,
  },
}))

import { ApiError } from '@/api/types'
import i18n, { loadMessageDomain, setLocale } from '@/i18n'
import { useAppStore } from '@/stores/app'
import {
  getAffiliateAttribution,
  storeAffiliateAttribution,
} from '@/utils/affiliate'
import SignUpView from '../SignUpView.vue'

describe('SignUpView affiliate attribution', () => {
  beforeEach(async () => {
    vi.clearAllMocks()
    localStorage.clear()
    route.query.aff = 'INVALID'
    const pinia = createPinia()
    setActivePinia(pinia)
    const app = useAppStore()
    app.phase = 'ready'
    await loadMessageDomain('auth')
    await setLocale('zh-CN')
  })

  it('shows URL attribution without silently confirming or persisting it', async () => {
    storeAffiliateAttribution('STORED-CODE')
    const pinia = createPinia()
    setActivePinia(pinia)
    const app = useAppStore()
    app.phase = 'ready'

    const wrapper = mount(SignUpView, {
      global: {
        plugins: [pinia, i18n],
        stubs: {
          AuthLayout: { template: '<div><slot /></div>' },
          PasswordStrengthMeter: true,
          RouterLink: true,
        },
      },
    })
    await flushPromises()

    expect(
      wrapper.get<HTMLInputElement>('[data-affiliate-attribution] input')
        .element.value
    ).toBe('INVALID')
    expect(
      wrapper.get<HTMLInputElement>(
        '[data-affiliate-attribution] input[type="checkbox"]'
      ).element.checked
    ).toBe(false)
    expect(getAffiliateAttribution()).toBe('')
    expect(validateAffiliate).not.toHaveBeenCalled()
    expect(wrapper.text()).not.toContain('邀请码无效')
    wrapper.unmount()
  })

  it('omits an unconfirmed URL invite from password registration', async () => {
    register.mockResolvedValue(undefined)
    const pinia = createPinia()
    setActivePinia(pinia)
    const app = useAppStore()
    app.phase = 'ready'
    const wrapper = mount(SignUpView, {
      global: {
        plugins: [pinia, i18n],
        stubs: {
          AuthLayout: { template: '<div><slot /></div>' },
          PasswordStrengthMeter: true,
          RouterLink: true,
        },
      },
    })
    await flushPromises()
    await wrapper.find('input[autocomplete="username"]').setValue('demo')
    for (const input of wrapper.findAll('input[autocomplete="new-password"]'))
      await input.setValue('password-123')
    await wrapper.find('form').trigger('submit')
    await flushPromises()

    expect(register).toHaveBeenCalledTimes(1)
    expect(register.mock.calls[0]?.[0].aff_code).toBeUndefined()
    expect(getAffiliateAttribution()).toBe('')
    wrapper.unmount()
  })

  it('sends a confirmed code and exposes stable affiliate registration errors', async () => {
    register.mockRejectedValueOnce(
      new ApiError('The invite code is invalid.', {
        code: 'AFFILIATE_CODE_INVALID',
        business: true,
      })
    )
    const pinia = createPinia()
    setActivePinia(pinia)
    const app = useAppStore()
    app.phase = 'ready'
    const wrapper = mount(SignUpView, {
      global: {
        plugins: [pinia, i18n],
        stubs: {
          AuthLayout: { template: '<div><slot /></div>' },
          PasswordStrengthMeter: true,
          RouterLink: true,
        },
      },
    })
    await flushPromises()
    // Password sign-up lists the code with the other fields, before the submit button.
    expect(wrapper.findAll('[data-affiliate-attribution]')).toHaveLength(1)
    expect(wrapper.find('form [data-affiliate-attribution]').exists()).toBe(
      true
    )
    await wrapper.find('input[autocomplete="username"]').setValue('demo')
    for (const input of wrapper.findAll('input[autocomplete="new-password"]'))
      await input.setValue('password-123')
    await wrapper
      .get<HTMLInputElement>(
        '[data-affiliate-attribution] input[type="checkbox"]'
      )
      .setValue(true)
    await wrapper.find('form').trigger('submit')
    await flushPromises()

    expect(register).toHaveBeenCalledWith(
      expect.objectContaining({ aff_code: 'INVALID' }),
      undefined
    )
    expect(
      wrapper.get('[data-affiliate-attribution] [role="alert"]').text()
    ).toContain('The invite code is invalid.')
    wrapper.unmount()
  })

  it('hides password registration and offers configured OAuth providers', async () => {
    route.query.aff = ''
    const pinia = createPinia()
    setActivePinia(pinia)
    const app = useAppStore()
    app.phase = 'ready'
    app.status = {
      password_register_enabled: false,
      github_oauth: true,
    }

    const wrapper = mount(SignUpView, {
      global: {
        plugins: [pinia, i18n],
        stubs: {
          AuthLayout: { template: '<div><slot /></div>' },
          PasswordStrengthMeter: true,
          RouterLink: true,
        },
      },
    })
    await flushPromises()

    expect(wrapper.find('form').exists()).toBe(false)
    // OAuth sign-up still carries the invite code, so the field stays outside the form.
    expect(wrapper.findAll('[data-affiliate-attribution]')).toHaveLength(1)
    expect(wrapper.text()).not.toContain('已关闭密码注册')
    expect(wrapper.text()).toContain('使用 GitHub 继续')
    wrapper.unmount()
  })
})

// Mirrors TurnstileWidget: reset() clears the token by emitting verified('').
const TurnstileStub = defineComponent({
  name: 'TurnstileWidget',
  emits: ['verified', 'unavailable'],
  setup(_, { emit, expose }) {
    expose({
      reset: () => {
        turnstileReset()
        emit('verified', '')
      },
    })
    return () => null
  },
})

function deferred() {
  let resolve!: () => void
  const promise = new Promise<void>((done) => {
    resolve = done
  })
  return { promise, resolve }
}

function mountTurnstileSignUp() {
  const pinia = createPinia()
  setActivePinia(pinia)
  const app = useAppStore()
  app.phase = 'ready'
  app.status = {
    email_verification: true,
    turnstile_check: true,
    turnstile_site_key: 'site-key',
  }
  return mount(SignUpView, {
    global: {
      plugins: [pinia, i18n],
      stubs: {
        AuthLayout: { template: '<div><slot /></div>' },
        PasswordStrengthMeter: true,
        RouterLink: true,
        TurnstileWidget: TurnstileStub,
      },
    },
  })
}

type SignUpWrapper = ReturnType<typeof mountTurnstileSignUp>

function sendButton(wrapper: SignUpWrapper) {
  return wrapper.get('button[data-send-code]')
}

async function fillForm(wrapper: SignUpWrapper) {
  await wrapper.find('input[autocomplete="username"]').setValue('demo')
  await wrapper.find('input[autocomplete="email"]').setValue('demo@example.com')
  for (const input of wrapper.findAll('input[autocomplete="new-password"]'))
    await input.setValue('password-123')
  await wrapper.find('input[autocomplete="one-time-code"]').setValue('123456')
}

async function verify(wrapper: SignUpWrapper, token: string) {
  wrapper.findComponent(TurnstileStub).vm.$emit('verified', token)
  await flushPromises()
}

describe('SignUpView Turnstile requests', () => {
  beforeEach(async () => {
    vi.resetAllMocks()
    localStorage.clear()
    await loadMessageDomain('auth')
    await setLocale('zh-CN')
  })

  it('spends one captured token per request and resets the widget after each', async () => {
    sendVerification.mockResolvedValue(undefined)
    register.mockResolvedValue(undefined)
    const wrapper = mountTurnstileSignUp()
    await flushPromises()
    await fillForm(wrapper)
    const send = sendButton(wrapper)
    const submit = wrapper.find('button[type="submit"]')
    expect(send.attributes('disabled')).toBeDefined()
    expect(submit.attributes('disabled')).toBeDefined()

    await verify(wrapper, 'mail-token')
    await send.trigger('click')
    await flushPromises()
    expect(sendVerification).toHaveBeenCalledWith(
      'demo@example.com',
      'mail-token'
    )
    expect(turnstileReset).toHaveBeenCalledTimes(1)
    expect(send.attributes('disabled')).toBeDefined()

    await verify(wrapper, 'register-token')
    await wrapper.find('form').trigger('submit')
    await flushPromises()
    expect(register).toHaveBeenCalledWith(
      expect.objectContaining({
        username: 'demo',
        email: 'demo@example.com',
        verification_code: '123456',
      }),
      'register-token'
    )
    expect(turnstileReset).toHaveBeenCalledTimes(2)
    expect(replace).toHaveBeenCalledWith({ name: 'sign-in', query: {} })
    wrapper.unmount()
  })

  it('keeps sending a code and registering mutually exclusive', async () => {
    const mail = deferred()
    const registration = deferred()
    sendVerification.mockReturnValue(mail.promise)
    register.mockReturnValue(registration.promise)
    const wrapper = mountTurnstileSignUp()
    await flushPromises()
    await fillForm(wrapper)

    await verify(wrapper, 'mail-token')
    await sendButton(wrapper).trigger('click')
    await verify(wrapper, 'late-token')
    expect(
      wrapper.find('button[type="submit"]').attributes('disabled')
    ).toBeDefined()
    await wrapper.find('form').trigger('submit')
    await flushPromises()
    expect(register).not.toHaveBeenCalled()
    mail.resolve()
    await flushPromises()

    await verify(wrapper, 'register-token')
    await wrapper.find('form').trigger('submit')
    await verify(wrapper, 'second-mail-token')
    expect(sendButton(wrapper).attributes('disabled')).toBeDefined()
    expect(sendVerification).toHaveBeenCalledTimes(1)
    expect(register).toHaveBeenCalledWith(expect.anything(), 'register-token')
    registration.resolve()
    await flushPromises()
    expect(turnstileReset).toHaveBeenCalledTimes(2)
    wrapper.unmount()
  })

  it('resets the widget after business and network failures', async () => {
    sendVerification
      .mockRejectedValueOnce(
        new ApiError('Email already in use', { business: true })
      )
      .mockRejectedValueOnce(new Error('Network Error'))
    register.mockRejectedValueOnce(
      new ApiError('Username taken', { business: true })
    )
    const wrapper = mountTurnstileSignUp()
    await flushPromises()
    await fillForm(wrapper)
    const send = sendButton(wrapper)

    await verify(wrapper, 'mail-token-1')
    await send.trigger('click')
    await flushPromises()
    await verify(wrapper, 'mail-token-2')
    await send.trigger('click')
    await flushPromises()
    await verify(wrapper, 'register-token')
    await wrapper.find('form').trigger('submit')
    await flushPromises()

    expect(sendVerification.mock.calls.map((call) => call[1])).toEqual([
      'mail-token-1',
      'mail-token-2',
    ])
    expect(register).toHaveBeenCalledWith(expect.anything(), 'register-token')
    expect(turnstileReset).toHaveBeenCalledTimes(3)
    expect(replace).not.toHaveBeenCalled()
    wrapper.unmount()
  })
})

function mountSignUp(emailVerification: boolean) {
  const pinia = createPinia()
  setActivePinia(pinia)
  const app = useAppStore()
  app.phase = 'ready'
  app.status = { email_verification: emailVerification }
  return mount(SignUpView, {
    global: {
      plugins: [pinia, i18n],
      stubs: {
        AuthLayout: { template: '<div><slot /></div>' },
        RouterLink: true,
      },
    },
  })
}

describe('SignUpView email verification', () => {
  beforeEach(async () => {
    vi.resetAllMocks()
    localStorage.clear()
    route.query.aff = ''
    await loadMessageDomain('auth')
    await setLocale('zh-CN')
  })

  it('starts with three fields and reveals an optional invite on demand', async () => {
    const wrapper = mountSignUp(false)
    await flushPromises()
    expect(wrapper.get('h1').text()).toBe('创建账户')
    expect(wrapper.get('button[type="submit"]').text()).toBe('注册')
    expect(wrapper.findAll('input')).toHaveLength(3)
    expect(wrapper.text()).not.toMatch(/最安心|一个 Key|建议至少|仅在本次登录/)
    expect(
      wrapper
        .get('input[autocomplete="new-password"]')
        .attributes('placeholder')
    ).toBe('8–128 个字符')
    const invite = wrapper.get('[data-affiliate-attribution]')
    await invite.get('button').trigger('click')
    await invite.get('input').setValue('MY-CODE')
    expect(
      invite.get<HTMLInputElement>('input[type="checkbox"]').element.checked
    ).toBe(true)
    await wrapper.get('input[autocomplete="username"]').setValue('demo')
    for (const input of wrapper.findAll('input[autocomplete="new-password"]'))
      await input.setValue('password-123')
    await wrapper.get('form').trigger('submit')
    await flushPromises()
    expect(register).toHaveBeenCalledWith(
      expect.objectContaining({ aff_code: 'MY-CODE' }),
      undefined
    )
    wrapper.unmount()
  })

  it('keeps one password error per field and accepts eight Unicode characters', async () => {
    const wrapper = mountSignUp(false)
    await flushPromises()
    const [password, confirmation] = wrapper.findAll(
      'input[autocomplete="new-password"]'
    )
    await wrapper.get('input[autocomplete="username"]').setValue('demo')
    await password.setValue('short')
    await confirmation.setValue('different')
    await wrapper.get('form').trigger('submit')
    expect(register).not.toHaveBeenCalled()
    expect(wrapper.text().match(/8–128/g)).toHaveLength(1)
    expect(wrapper.text().match(/不一致/g)).toHaveLength(1)
    expect(wrapper.text()).not.toContain('建议至少')
    for (const input of [password, confirmation])
      await input.setValue('🍂'.repeat(8))
    expect(wrapper.text()).not.toMatch(/不一致|8–128/)
    expect(wrapper.get('[role="status"]').text()).toBeTruthy()
    await wrapper.get('form').trigger('submit')
    await flushPromises()
    expect(register).toHaveBeenCalledOnce()
    wrapper.unmount()
  })

  it('keeps email verification after passwords and rejects a missing code locally', async () => {
    const wrapper = mountSignUp(true)
    await flushPromises()
    expect(
      wrapper.findAll('input').map((input) => input.attributes('autocomplete'))
    ).toEqual([
      'username',
      'new-password',
      'new-password',
      'email',
      'one-time-code',
    ])
    await fillForm(wrapper)
    await wrapper.get('input[autocomplete="one-time-code"]').setValue('  ')
    await wrapper.get('form').trigger('submit')
    await flushPromises()
    expect(register).not.toHaveBeenCalled()
    expect(wrapper.text()).toContain('请输入邮箱验证码')
    wrapper.unmount()
  })

  it('validates before sending and waits 30 seconds only after success', async () => {
    vi.useFakeTimers({ toFake: ['setInterval', 'clearInterval'] })
    const wrapper = mountSignUp(true)
    try {
      await flushPromises()
      const email = wrapper.get('input[autocomplete="email"]')
      const send = sendButton(wrapper)
      await email.setValue('wrong')
      await send.trigger('click')
      expect(sendVerification).not.toHaveBeenCalled()
      expect(wrapper.text()).toContain('邮箱格式不正确')
      await email.setValue('demo@example.com')
      await send.trigger('click')
      await flushPromises()
      expect(sendVerification).toHaveBeenCalledOnce()
      expect(send.text()).toContain('30')
      expect(send.attributes('disabled')).toBeDefined()
      await vi.advanceTimersByTimeAsync(30000)
      expect(send.attributes('disabled')).toBeUndefined()
      await send.trigger('click')
      expect(sendVerification).toHaveBeenCalledTimes(2)
    } finally {
      wrapper.unmount()
      vi.useRealTimers()
    }
  })

  it('rejects long usernames and clears a stale code when the address changes', async () => {
    const wrapper = mountSignUp(true)
    await flushPromises()
    await fillForm(wrapper)
    const name = wrapper.get('input[autocomplete="username"]')
    await name.setValue('用'.repeat(21))
    await wrapper.get('form').trigger('submit')
    expect(name.attributes('aria-invalid')).toBe('true')
    expect(register).not.toHaveBeenCalled()
    await name.setValue('用'.repeat(20))
    expect(name.attributes('aria-invalid')).toBe('false')
    await wrapper
      .get('input[autocomplete="email"]')
      .setValue('other@example.com')
    expect(
      wrapper.get<HTMLInputElement>('input[autocomplete="one-time-code"]')
        .element.value
    ).toBe('')
    wrapper.unmount()
  })

  it('labels the verification input independently from the send-code action', async () => {
    const wrapper = mountSignUp(true)
    await flushPromises()
    const code = wrapper.get<HTMLInputElement>(
      'input[autocomplete="one-time-code"]'
    )
    const label = wrapper.get(`label[for="${code.element.id}"]`)
    expect(label.text()).toBe(i18n.global.t('auth.verificationCode'))
    expect(code.element.labels).toHaveLength(1)
    const send = wrapper
      .findAll('button')
      .find((button) => button.text() === i18n.global.t('auth.sendCode'))!
    expect(send.element.closest('label')).toBeNull()
    expect(send.attributes('type')).toBe('button')
    expect(send.element.parentElement).toBe(
      code.element.parentElement?.parentElement
    )
    expect(send.element.parentElement?.classList.contains('gap-2')).toBe(true)
    wrapper.unmount()
  })

  it('registers without email fields when verification is off', async () => {
    register.mockResolvedValue(undefined)
    const wrapper = mountSignUp(false)
    await flushPromises()
    expect(wrapper.find('input[autocomplete="email"]').exists()).toBe(false)
    expect(wrapper.find('input[autocomplete="one-time-code"]').exists()).toBe(
      false
    )

    await wrapper.find('input[autocomplete="username"]').setValue('demo')
    for (const input of wrapper.findAll('input[autocomplete="new-password"]'))
      await input.setValue('password-123')
    await wrapper.find('form').trigger('submit')
    await flushPromises()

    expect(register).toHaveBeenCalledTimes(1)
    const payload = register.mock.calls[0][0]
    expect(Object.keys(payload)).not.toContain('email')
    expect(Object.keys(payload)).not.toContain('verification_code')
    expect(payload).toMatchObject({
      username: 'demo',
      password: 'password-123',
    })
    expect(replace).toHaveBeenCalledWith({ name: 'sign-in', query: {} })
    wrapper.unmount()
  })

  it('requires a valid email and sends the code when verification is on', async () => {
    register.mockResolvedValue(undefined)
    const wrapper = mountSignUp(true)
    await flushPromises()
    const inputs = wrapper.findAll('input').map((input) => input.attributes())
    const emailIndex = inputs.findIndex((a) => a.autocomplete === 'email')
    expect(inputs[emailIndex + 1]?.autocomplete).toBe('one-time-code')
    expect(wrapper.text()).toContain('邮箱验证码')
    expect(wrapper.text()).toContain('发送验证码')

    await wrapper.find('input[autocomplete="username"]').setValue('demo')
    for (const input of wrapper.findAll('input[autocomplete="new-password"]'))
      await input.setValue('password-123')
    await wrapper.find('form').trigger('submit')
    await flushPromises()
    expect(register).not.toHaveBeenCalled()
    expect(wrapper.text()).toContain('邮箱格式不正确')

    await wrapper
      .find('input[autocomplete="email"]')
      .setValue('demo@example.com')
    await wrapper.find('input[autocomplete="one-time-code"]').setValue('123456')
    await wrapper.find('form').trigger('submit')
    await flushPromises()
    expect(register.mock.calls[0][0]).toEqual({
      username: 'demo',
      password: 'password-123',
      email: 'demo@example.com',
      verification_code: '123456',
    })
    wrapper.unmount()
  })
})

describe('SignUpView legal consent', () => {
  beforeEach(async () => {
    vi.resetAllMocks()
    localStorage.clear()
    route.query.aff = ''
    await loadMessageDomain('auth')
    await setLocale('zh-CN')
  })

  function mountWithStatus(status: Record<string, unknown>) {
    const pinia = createPinia()
    setActivePinia(pinia)
    const app = useAppStore()
    app.phase = 'ready'
    app.status = status
    return mount(SignUpView, {
      global: {
        plugins: [pinia, i18n],
        stubs: {
          AuthLayout: { template: '<div><slot /></div>' },
          PasswordStrengthMeter: true,
          RouterLink: true,
        },
      },
    })
  }

  it('does not offer password or provider sign-up when registration is closed', async () => {
    const wrapper = mountWithStatus({
      register_enabled: false,
      github_oauth: true,
    })
    await flushPromises()
    expect(wrapper.text()).toContain('当前暂时无法注册')
    expect(wrapper.find('form').exists()).toBe(false)
    expect(wrapper.text()).not.toContain('GitHub')
    wrapper.unmount()
  })

  it('registers only after the published user agreement is accepted', async () => {
    register.mockResolvedValue(undefined)
    const wrapper = mountWithStatus({ user_agreement_enabled: true })
    await flushPromises()
    await wrapper.find('input[autocomplete="username"]').setValue('demo')
    for (const input of wrapper.findAll('input[autocomplete="new-password"]'))
      await input.setValue('password-123')
    const submit = wrapper.get('button[type="submit"]')
    expect(submit.attributes('disabled')).toBeDefined()
    await wrapper.get('form').trigger('submit')
    await flushPromises()
    expect(register).not.toHaveBeenCalled()

    await wrapper
      .get('[data-legal-consent] input[type="checkbox"]')
      .setValue(true)
    expect(submit.attributes('disabled')).toBeUndefined()
    await wrapper.get('form').trigger('submit')
    await flushPromises()
    expect(register).toHaveBeenCalledOnce()
    wrapper.unmount()
  })

  it('asks for consent above OAuth providers when password registration is off', async () => {
    const wrapper = mountWithStatus({
      password_register_enabled: false,
      github_oauth: true,
      privacy_policy_enabled: true,
    })
    await flushPromises()
    expect(wrapper.find('form').exists()).toBe(false)
    expect(wrapper.findAll('[data-legal-consent]')).toHaveLength(1)
    const github = wrapper
      .findAll('button')
      .find((button) => button.text() === '使用 GitHub 继续')!
    expect(github.attributes('disabled')).toBeDefined()
    await wrapper
      .get('[data-legal-consent] input[type="checkbox"]')
      .setValue(true)
    expect(github.attributes('disabled')).toBeUndefined()
    wrapper.unmount()
  })
})
