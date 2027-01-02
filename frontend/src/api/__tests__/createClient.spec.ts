import { describe, expect, it, vi } from 'vitest'

import { createApiClient } from '@/api/createClient'
import { AuthSessionInvalidatedError } from '@/api/authSession'
import type { ApiTransport } from '@/api/transport'
import { ApiError } from '@/api/types'
import { setLocale } from '@/i18n'
import { mergeServerMessages } from '@/i18n/serverMessages'

describe('API client request scope', () => {
  it.each(['postEnvelope', 'putEnvelope'] as const)(
    'preserves committed-write metadata through %s',
    async (method) => {
      const response = { success: true, data: 2, publication_pending: 1 }
      const request = vi.fn().mockResolvedValue(response)
      const client = createApiClient({ request } as ApiTransport)
      await expect(client[method]('/status', { status: 2 })).resolves.toEqual(
        response
      )
      expect(request).toHaveBeenCalledWith(
        method === 'postEnvelope' ? 'POST' : 'PUT',
        '/status',
        { data: { status: 2 } }
      )
      request.mockResolvedValue({ success: false, message: 'Denied' })
      await expect(client[method]('/status')).rejects.toMatchObject({
        business: true,
      })
    }
  )
  it('preserves pagination metadata without mixing plain and envelope requests', async () => {
    const request = vi
      .fn()
      .mockResolvedValue({ success: true, data: ['task'], total: 42 })
    const client = createApiClient({ request } as ApiTransport)
    const [data, envelope] = await Promise.all([
      client.get('/tasks'),
      client.getEnvelope('/tasks'),
    ])
    expect(data).toEqual(['task'])
    expect(envelope).toEqual({ success: true, data: ['task'], total: 42 })
    expect(request).toHaveBeenCalledTimes(2)
  })
  it.each(['post', 'put', 'patch', 'delete'] as const)(
    'accepts an acknowledged %s mutation without a response body',
    async (method) => {
      const client = createApiClient({
        request: vi.fn().mockResolvedValue({ success: true, message: '' }),
      } as unknown as ApiTransport)
      await expect(client[method]('/api/option/bulk')).resolves.toBeUndefined()
    }
  )

  it('keeps the whole business envelope for details reported beside data', async () => {
    const response = {
      success: false,
      message: 'Partial failure',
      data: 1,
      failed_ids: [102],
    }
    const client = createApiClient({
      request: vi.fn().mockResolvedValue(response),
    } as ApiTransport)
    await expect(client.postEnvelope('/batch', {})).rejects.toMatchObject({
      business: true,
      data: 1,
      envelope: response,
    })
  })

  it('preserves stable business error codes', async () => {
    const client = createApiClient({
      request: vi.fn().mockResolvedValue({
        success: false,
        code: 'INVALID_OPTION',
        message: 'Invalid option',
        data: { fields: ['example'] },
      }),
    } as unknown as ApiTransport)
    await expect(client.put('/api/option/bulk')).rejects.toMatchObject({
      business: true,
      code: 'INVALID_OPTION',
      data: { fields: ['example'] },
    })
  })

  it('falls back to error_code when code is absent or empty on business errors', async () => {
    const request = vi
      .fn()
      .mockResolvedValueOnce({
        success: false,
        code: '',
        error_code: 'channel_test_unsupported',
        message:
          'Channel tests only support synchronous image generation for task endpoints',
      })
      .mockResolvedValueOnce({
        success: false,
        error_code: 'channel_test_unsupported',
        message: 'No supported test endpoint is enabled for this model.',
      })
    const client = createApiClient({ request } as unknown as ApiTransport)
    await expect(
      client.getEnvelope('/api/channel/test/7')
    ).rejects.toMatchObject({
      business: true,
      code: 'channel_test_unsupported',
    })
    await expect(
      client.getEnvelope('/api/channel/test/8')
    ).rejects.toMatchObject({
      business: true,
      code: 'channel_test_unsupported',
    })
  })
  it('translates a business error message key in the console language', async () => {
    mergeServerMessages('zh-CN', {
      'Channel {{id}} is busy': '渠道 {{id}} 正忙',
    })
    const client = createApiClient({
      request: vi.fn().mockResolvedValue({
        success: false,
        code: 'CHANNEL_BUSY',
        message: 'Channel 7 is busy',
        message_key: 'Channel {{id}} is busy',
        message_params: { id: 7 },
        data: { retry: true },
      }),
    } as unknown as ApiTransport)
    try {
      await setLocale('zh-CN')
      await expect(client.post('/api/channel/test')).rejects.toMatchObject({
        message: '渠道 7 正忙',
        business: true,
        code: 'CHANNEL_BUSY',
        data: { retry: true },
      })
      await setLocale('en')
      await expect(client.post('/api/channel/test')).rejects.toMatchObject({
        message: 'Channel 7 is busy',
      })
    } finally {
      await setLocale('en')
    }
  })
  it('forwards PATCH bodies through the transport', async () => {
    const request = vi.fn().mockResolvedValue({
      success: true,
      data: { updated: true },
    })
    const client = createApiClient({ request } as ApiTransport)

    await expect(
      client.patch('/api/test/resource/1', { enabled: false })
    ).resolves.toEqual({ updated: true })
    expect(request).toHaveBeenCalledWith('PATCH', '/api/test/resource/1', {
      data: { enabled: false },
    })
  })

  it('accepts a dataless success only when the caller reads the envelope', async () => {
    // GET /api/verification and /api/reset_password answer {success, message}.
    const dataless = { success: true, message: '' }
    const client = createApiClient({
      request: vi.fn().mockResolvedValue(dataless),
    } as ApiTransport)

    await expect(client.getEnvelope('/api/verification')).resolves.toEqual(
      dataless
    )
    await expect(client.get('/api/verification')).rejects.toMatchObject({
      code: 'INVALID_RESPONSE',
    })
  })

  it('forwards POST query params and timeout through the transport', async () => {
    const request = vi.fn().mockResolvedValue({ success: true, data: null })
    const client = createApiClient({ request } as ApiTransport)

    await client.post(
      '/api/user/login',
      { username: 'demo' },
      { params: { turnstile: 'token' }, timeoutMs: 120_000 }
    )
    expect(request).toHaveBeenCalledWith('POST', '/api/user/login', {
      data: { username: 'demo' },
      params: { turnstile: 'token' },
      timeoutMs: 120_000,
    })
  })

  it('rejects nonstandard response envelopes for every endpoint', async () => {
    const endpoints = ['/api/user/self', '/api/user/pay']
    for (const url of endpoints) {
      const client = createApiClient({
        request: vi.fn().mockResolvedValue({
          message: 'success',
          data: { checkout_url: `https://pay.test/${url.length}` },
        }),
      } as ApiTransport)
      await expect(client.post(url)).rejects.toMatchObject({
        code: 'INVALID_RESPONSE',
      })
    }
  })

  it.each([null, { success: 'true', data: {} }, { success: true }])(
    'rejects malformed unified envelopes: %j',
    async (envelope) => {
      const client = createApiClient({
        request: vi.fn().mockResolvedValue(envelope),
      } as unknown as ApiTransport)

      await expect(client.get('/api/user/self')).rejects.toMatchObject({
        status: 502,
        code: 'INVALID_RESPONSE',
      })
    }
  )

  it('does not deduplicate GET requests across authentication sessions', async () => {
    let scope = 1
    const request = vi.fn().mockResolvedValue({
      success: true,
      data: { ok: true },
    })
    const client = createApiClient({ request } as ApiTransport, {
      getRequestScope: () => scope,
    })

    const first = client.get('/api/user/self')
    scope = 2
    const second = client.get('/api/user/self')

    await expect(first).rejects.toMatchObject({
      status: 409,
      code: 'AUTH_SESSION_CHANGED',
    })
    await expect(second).resolves.toEqual({ ok: true })
    expect(request).toHaveBeenCalledTimes(2)
  })

  it('does not report an obsolete 401 as an unauthorized current session', async () => {
    let scope = 1
    let rejectRequest: ((error: ApiError) => void) | undefined
    const pendingRequest = new Promise<never>((_resolve, reject) => {
      rejectRequest = reject
    })
    const onUnauthorized = vi.fn()
    const client = createApiClient(
      { request: vi.fn().mockReturnValue(pendingRequest) } as ApiTransport,
      { getRequestScope: () => scope, onUnauthorized }
    )

    const pending = client.get('/api/user/self')
    scope = 2
    rejectRequest?.(new ApiError('Unauthorized', { status: 401 }))

    await expect(pending).rejects.toMatchObject({
      status: 409,
      code: 'AUTH_SESSION_CHANGED',
    })
    expect(onUnauthorized).not.toHaveBeenCalled()
  })

  it('reports a conditional refresh invalidation after the scope is cleared', async () => {
    let scope = 1
    const onUnauthorized = vi.fn()
    const request = vi.fn().mockImplementation(async () => {
      scope = 2
      throw new AuthSessionInvalidatedError()
    })
    const client = createApiClient({ request } as ApiTransport, {
      getRequestScope: () => scope,
      onUnauthorized,
    })

    await expect(client.get('/api/user/self')).rejects.toMatchObject({
      status: 401,
      code: 'AUTH_SESSION_INVALIDATED',
    })
    expect(onUnauthorized).toHaveBeenCalledOnce()
  })

  it('keeps business, unauthorized, network, and malformed responses distinct', async () => {
    const onUnauthorized = vi.fn()
    const businessClient = createApiClient({
      request: vi.fn().mockResolvedValue({
        success: false,
        message: 'quota exhausted',
      }),
    } as ApiTransport)
    await expect(businessClient.get('/api/token/')).rejects.toMatchObject({
      business: true,
      message: 'quota exhausted',
    })

    const unauthorizedClient = createApiClient(
      {
        request: vi
          .fn()
          .mockRejectedValue(new ApiError('Unauthorized', { status: 401 })),
      } as ApiTransport,
      { onUnauthorized }
    )
    await expect(
      unauthorizedClient.get('/api/user/self')
    ).rejects.toMatchObject({ status: 401 })
    expect(onUnauthorized).toHaveBeenCalledOnce()

    const networkError = new Error('network unavailable')
    const networkClient = createApiClient({
      request: vi.fn().mockRejectedValue(networkError),
    } as ApiTransport)
    await expect(networkClient.get('/api/user/self')).rejects.toBe(networkError)

    const malformedClient = createApiClient({
      request: vi.fn().mockResolvedValue({ message: 'success', data: {} }),
    } as ApiTransport)
    await expect(malformedClient.get('/api/user/self')).rejects.toMatchObject({
      status: 502,
      code: 'INVALID_RESPONSE',
    })
  })
})
