import { getLocale } from '@/i18n'
import { serverResponseMessage } from '@/i18n/serverMessages'

import { ApiError, type ApiEnvelope } from './types'
import type { ApiTransport, RequestOptions } from './transport'
import { AuthSessionInvalidatedError } from './authSession'

export interface ApiClient {
  getEnvelope<T>(
    url: string,
    params?: Record<string, unknown>,
    options?: Pick<RequestOptions, 'signal' | 'headers'>
  ): Promise<ApiEnvelope<T>>
  get<T>(
    url: string,
    params?: Record<string, unknown>,
    options?: Pick<RequestOptions, 'signal' | 'headers'>
  ): Promise<T>
  post<T>(
    url: string,
    data?: unknown,
    options?: Pick<
      RequestOptions,
      'signal' | 'headers' | 'params' | 'timeoutMs'
    >
  ): Promise<T>
  postEnvelope<T>(
    url: string,
    data?: unknown,
    options?: Pick<
      RequestOptions,
      'signal' | 'headers' | 'params' | 'timeoutMs'
    >
  ): Promise<ApiEnvelope<T>>
  put<T>(
    url: string,
    data?: unknown,
    options?: Pick<RequestOptions, 'signal' | 'headers'>
  ): Promise<T>
  putEnvelope<T>(
    url: string,
    data?: unknown,
    options?: Pick<RequestOptions, 'signal' | 'headers'>
  ): Promise<ApiEnvelope<T>>
  patch<T>(
    url: string,
    data?: unknown,
    options?: Pick<RequestOptions, 'signal' | 'headers'>
  ): Promise<T>
  delete<T>(
    url: string,
    params?: Record<string, unknown>,
    options?: Pick<RequestOptions, 'signal' | 'headers'>
  ): Promise<T>
  getBlob(
    url: string,
    options?: Pick<RequestOptions, 'signal' | 'headers' | 'timeoutMs'>
  ): Promise<Blob>
  /** Opens a GET body as a stream; it has no total timeout. */
  getStream(
    url: string,
    options?: Pick<RequestOptions, 'signal' | 'headers'>
  ): Promise<ReadableStream<Uint8Array>>
}

export interface ApiClientOptions {
  onUnauthorized?: () => void
  getRequestScope?: () => number
}

/** Native channel tests report relay failures as a top-level error_code. */
function businessErrorCode(payload: {
  code?: unknown
  error_code?: unknown
}): string | undefined {
  if (typeof payload.code === 'string' && payload.code) return payload.code
  if (typeof payload.error_code === 'string' && payload.error_code)
    return payload.error_code
  return undefined
}

export function createApiClient(
  transport: ApiTransport,
  clientOptions: ApiClientOptions = {}
): ApiClient {
  const inflightGet = new Map<string, Promise<unknown>>()

  function isRequestScopeCurrent(requestScope: number | undefined): boolean {
    return (
      requestScope === undefined ||
      clientOptions.getRequestScope?.() === requestScope
    )
  }

  function isCurrentSessionInvalidation(error: unknown): boolean {
    return error instanceof AuthSessionInvalidatedError
  }

  async function request<T>(
    method: 'GET' | 'POST' | 'PUT' | 'PATCH' | 'DELETE',
    url: string,
    options: RequestOptions = {},
    includeEnvelope = false
  ): Promise<T> {
    const requestScope = clientOptions.getRequestScope?.()
    const dedupKey =
      method === 'GET' && !options.signal
        ? `${requestScope ?? 'global'}::${includeEnvelope}::${url}::${JSON.stringify(options.params ?? {})}`
        : null
    if (dedupKey && inflightGet.has(dedupKey)) {
      return inflightGet.get(dedupKey) as Promise<T>
    }

    const execution = transport
      .request<T>(method, url, options)
      .then((envelope) => {
        if (!isRequestScopeCurrent(requestScope)) {
          throw new ApiError(
            'Authentication session changed while the request was pending',
            { status: 409, code: 'AUTH_SESSION_CHANGED' }
          )
        }
        const payload = envelope as unknown as {
          success?: boolean
          message?: string
          code?: string
          error_code?: string
          data?: unknown
        }
        if (
          !payload ||
          typeof payload !== 'object' ||
          typeof payload.success !== 'boolean' ||
          (payload.success &&
            method === 'GET' &&
            !includeEnvelope &&
            !Object.hasOwn(payload, 'data'))
        ) {
          throw new ApiError('Invalid API response envelope', {
            status: 502,
            code: 'INVALID_RESPONSE',
          })
        }
        if (!envelope.success) {
          const message =
            serverResponseMessage(getLocale(), payload) || 'Request failed'
          throw new ApiError(message, {
            status: 200,
            business: true,
            data: payload.data,
            envelope: payload,
            code: businessErrorCode(payload),
          })
        }
        return includeEnvelope ? (envelope as unknown as T) : envelope.data
      })
      .catch((error: unknown) => {
        if (
          !isRequestScopeCurrent(requestScope) &&
          !isCurrentSessionInvalidation(error)
        ) {
          throw new ApiError(
            'Authentication session changed while the request was pending',
            { status: 409, code: 'AUTH_SESSION_CHANGED', cause: error }
          )
        }
        if (error instanceof ApiError && error.status === 401) {
          clientOptions.onUnauthorized?.()
        }
        throw error
      })

    if (dedupKey) {
      inflightGet.set(dedupKey, execution)
      execution.then(
        () => inflightGet.delete(dedupKey),
        () => inflightGet.delete(dedupKey)
      )
    }
    return execution
  }

  return {
    getEnvelope: (url, params, options) =>
      request('GET', url, { ...options, params }, true),
    get: (url, params, options) => request('GET', url, { ...options, params }),
    post: (url, data, options) => request('POST', url, { ...options, data }),
    postEnvelope: (url, data, options) =>
      request('POST', url, { ...options, data }, true),
    put: (url, data, options) => request('PUT', url, { ...options, data }),
    putEnvelope: (url, data, options) =>
      request('PUT', url, { ...options, data }, true),
    patch: (url, data, options) => request('PATCH', url, { ...options, data }),
    delete: (url, params, options) =>
      request('DELETE', url, { ...options, params }),
    getBlob: (url, options) => {
      if (!transport.getBlob) {
        return Promise.reject(
          new ApiError('Binary downloads are not supported by this transport', {
            status: 501,
            code: 'BINARY_DOWNLOAD_UNSUPPORTED',
          })
        )
      }
      return transport.getBlob(url, options)
    },
    getStream: (url, options) => {
      if (!transport.getStream) {
        return Promise.reject(
          new ApiError(
            'Streaming downloads are not supported by this transport',
            {
              status: 501,
              code: 'STREAM_DOWNLOAD_UNSUPPORTED',
            }
          )
        )
      }
      return transport.getStream(url, options)
    },
  }
}
