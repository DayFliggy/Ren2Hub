import { describe, expect, it } from 'vitest'

import {
  parseDrawingLogPage,
  parseLogPage,
  parseLogStat,
  parseAuditLogPage,
  parsePerfMetricsSummary,
  parsePricingModels,
  parsePricingModelsPartial,
  parseRedemption,
  parseTaskArtifactsResult,
  parseTaskLogPage,
  parseTokenPage,
  parseUsageRows,
  parseUserModels,
} from '@/api/liveContracts'

function expectInvalidResponse(parse: () => unknown): void {
  try {
    parse()
    throw new Error('expected INVALID_RESPONSE')
  } catch (error) {
    expect(error).toMatchObject({
      status: 502,
      code: 'INVALID_RESPONSE',
    })
  }
}

function pricingResponse(overrides: Record<string, unknown> = {}) {
  return {
    model_name: 'gpt-4o',
    description: 'Fast model',
    owner_by: 'OpenAI',
    supported_endpoint_types: ['chat'],
    quota_type: 0,
    model_ratio: 0.5,
    completion_ratio: 1.2,
    cache_ratio: 0.25,
    ...overrides,
  }
}

describe('live API contracts', () => {
  it('preserves unavailable prices and serving-provider units without a zero rate', () => {
    const units = { alpha: { seconds: { type: 'number', unit: 'second' } } }
    const [item] = parsePricingModels([
      pricingResponse({
        price_unavailable: true,
        model_ratio: undefined,
        billing_plugin_usage_schemas: units,
        billing_plugin_variants: [
          {
            plugin_key: 'beta',
            plugin_name: 'Beta',
            billing_mode: 'tiered_expr',
            billing_expr: '',
          },
        ],
      }),
    ])
    expect(item).toMatchObject({
      price_unavailable: true,
      billing_plugin_usage_schemas: units,
      billing_plugin_variants: [{ billing_mode: 'unconfigured' }],
    })
    expect(item?.model_ratio).toBeUndefined()
  })
  it('preserves unconfigured models and plugin availability without inventing a price', () => {
    const [parsed] = parsePricingModels([
      pricingResponse({
        billing_mode: 'unconfigured',
        model_ratio: undefined,
        billing_plugin_variants: [
          {
            plugin_key: 'available',
            plugin_name: 'Available',
            billing_mode: 'tiered_expr',
            billing_expr: 'u("seconds") * 0.4',
          },
          {
            plugin_key: 'incompatible',
            plugin_name: 'Incompatible',
            billing_mode: 'unconfigured',
            billing_expr: 'u("removed") * 0.4',
          },
        ],
      }),
    ])
    expect(parsed?.billing_mode).toBe('unconfigured')
    expect(parsed?.model_ratio).toBeUndefined()
    expect(
      parsed?.billing_plugin_variants?.map((item) => item.billing_mode)
    ).toEqual(['tiered_expr', 'unconfigured'])
  })
  it('retains valid models and reports malformed prices without inventing free prices', () => {
    const parsed = parsePricingModelsPartial([
      pricingResponse(),
      { model_name: 'missing' },
      pricingResponse({ model_name: 'bad', model_ratio: -1 }),
    ])
    expect(parsed.models).toHaveLength(1)
    expect(parsed.issues.map((issue) => issue.model_name)).toEqual([
      'missing',
      'bad',
    ])
    expectInvalidResponse(() => parsePricingModelsPartial({ data: [] }))
  })
  it('preserves explicit zero and rejects incomplete expressions', () => {
    expect(
      parsePricingModels([pricingResponse({ model_ratio: 0 })])[0]?.model_ratio
    ).toBe(0)
    expectInvalidResponse(() =>
      parsePricingModels([
        pricingResponse({ billing_mode: 'tiered_expr', billing_expr: '' }),
      ])
    )
  })
  it('parses user models in both supported backend shapes', () => {
    expect(parseUserModels(['gpt-4o', 'claude-3-7-sonnet'])).toEqual([
      'gpt-4o',
      'claude-3-7-sonnet',
    ])
    expect(parseUserModels({ models: [] })).toEqual([])
    expectInvalidResponse(() => parseUserModels({ models: [1] }))
  })

  it('parses model pricing and performance summaries with optional metadata', () => {
    expect(parsePricingModels([pricingResponse()])[0]).toMatchObject({
      model_name: 'gpt-4o',
      model_ratio: 0.5,
      owner_by: 'OpenAI',
    })
    expect(
      parsePerfMetricsSummary({
        models: [
          {
            model_name: 'gpt-4o',
            avg_latency_ms: 850,
            success_rate: 99.5,
            avg_tps: 42,
          },
        ],
      })[0]
    ).toEqual({
      model_name: 'gpt-4o',
      avg_latency_ms: 850,
      success_rate: 99.5,
      avg_tps: 42,
    })
    expectInvalidResponse(() => parsePricingModels([{ model_name: 'gpt-4o' }]))
    expectInvalidResponse(() => parsePerfMetricsSummary({ models: [{}] }))
    expect(parsePerfMetricsSummary({ summary: null, models: [] })).toEqual([])
    for (const invalid of [
      { success_rate: 100.5 },
      { success_rate: -1 },
      { avg_latency_ms: -1 },
      { avg_tps: -0.5 },
    ])
      expectInvalidResponse(() =>
        parsePerfMetricsSummary({
          models: [
            {
              model_name: 'gpt-4o',
              avg_latency_ms: 850,
              success_rate: 99.5,
              avg_tps: 42,
              ...invalid,
            },
          ],
        })
      )
  })

  it('rejects missing and negative model prices', () => {
    expectInvalidResponse(() =>
      parsePricingModels([pricingResponse({ model_ratio: undefined })])
    )
    expectInvalidResponse(() =>
      parsePricingModels([pricingResponse({ quota_type: 1, model_price: -1 })])
    )
  })

  it('parses native quota/rpm/tpm statistics', () => {
    expect(parseLogStat({ quota: 500, rpm: 2, tpm: 70 })).toEqual({
      quota: '500',
      rpm: 2,
      tpm: 70,
    })
    expectInvalidResponse(() => parseLogStat({ quota: 500 }))
  })

  it('uses the route type returned by the backend and normalizes token limits', () => {
    const page = parseTokenPage({
      page: 1,
      page_size: 20,
      total: 1,
      items: [
        {
          id: 7,
          name: 'vip-key',
          key: 'sk-12**********7890',
          type: 'ordered',
          selected_only: true,
          route_channel_count: 3,
          status: 1,
          used_quota: 120,
          remain_quota: 880,
          group: 'default',
          auto_groups: null,
          cross_group_retry: false,
          unlimited_quota: false,
          model_limits_enabled: true,
          model_limits: 'gpt-4o, claude-3-7-sonnet',
          allow_ips: '127.0.0.1\n10.0.0.1',
          expired_time: -1,
          created_time: 1_700_000_000,
        },
      ],
    })

    expect(page.items[0]).toMatchObject({
      type: 'ordered',
      selected_only: true,
      route_channel_count: 3,
      allow_user_quota_query: false,
      model_limits: ['gpt-4o', 'claude-3-7-sonnet'],
      ip_limits: ['127.0.0.1', '10.0.0.1'],
    })
    expect(
      parseTokenPage({ page: 1, page_size: 20, total: 0, items: [] }).items
    ).toEqual([])
    expectInvalidResponse(() =>
      parseTokenPage({ page: 1, page_size: 20, total: 1, items: [{}] })
    )
  })

  it('rejects a retired manual type and requires the route scope and entry count', () => {
    const token = {
      id: 7,
      name: 'scoped-key',
      key: 'sk-****',
      type: 'auto',
      selected_only: false,
      route_channel_count: 0,
      status: 1,
      used_quota: 0,
      remain_quota: 0,
      unlimited_quota: true,
      expired_time: -1,
      created_time: 1,
    }
    const parse = (item: Record<string, unknown>) =>
      parseTokenPage({ page: 1, page_size: 20, total: 1, items: [item] })
        .items[0]
    expect(parse(token)).toMatchObject({
      type: 'auto',
      selected_only: false,
      route_channel_count: 0,
    })
    for (const field of [
      { type: 'manual' },
      { selected_only: undefined },
      { selected_only: 'true' },
      { route_channel_count: undefined },
      { route_channel_count: -1 },
      { route_channel_count: 1.5 },
    ]) {
      expectInvalidResponse(() => parse({ ...token, ...field }))
    }
  })

  it('requires explicit boolean wallet-query permission and treats old responses as disabled', () => {
    const token = {
      id: 1,
      name: 'wallet-query',
      key: 'sk-****',
      type: 'auto',
      selected_only: false,
      route_channel_count: 0,
      status: 1,
      used_quota: 0,
      remain_quota: 0,
      group: 'default',
      auto_groups: [],
      cross_group_retry: false,
      unlimited_quota: true,
      expired_time: -1,
      created_time: 1,
    }
    const parse = (item: Record<string, unknown>) =>
      parseTokenPage({ page: 1, page_size: 20, total: 1, items: [item] })
        .items[0]
    expect(parse(token).allow_user_quota_query).toBe(false)
    for (const value of [true, false]) {
      expect(
        parse({ ...token, allow_user_quota_query: value })
          .allow_user_quota_query
      ).toBe(value)
    }
    for (const value of [null, 'false', 1]) {
      expectInvalidResponse(() =>
        parse({ ...token, allow_user_quota_query: value })
      )
    }
  })

  it('parses usage rows and rejects missing required fields', () => {
    expect(
      parseUsageRows([
        {
          model_name: 'gpt-4o',
          created_at: 1_700_000_000,
          count: 2,
          quota: 300,
          token_used: 42,
        },
      ])
    ).toEqual([
      {
        model_name: 'gpt-4o',
        created_at: 1_700_000_000,
        count: 2,
        quota: '300',
        token_used: 42,
      },
    ])
    expect(parseUsageRows([])).toEqual([])
    expectInvalidResponse(() => parseUsageRows([{ model_name: 'gpt-4o' }]))
  })

  it('reads the credited total and bonus of a redemption envelope', () => {
    expect(
      parseRedemption({ success: true, data: 525000, bonus_quota: 25000 })
    ).toEqual({ quota: '525000', bonus_quota: '25000' })
    expect(
      parseRedemption({ success: true, data: 500000, bonus_quota: 0 })
    ).toEqual({ quota: '500000', bonus_quota: '0' })
    for (const envelope of [
      500000,
      { success: true, data: '500000', bonus_quota: 0 },
      { success: true, data: 500000 },
      { success: true, data: 500000, bonus_quota: 500000 },
      { success: true, data: 500000, bonus_quota: -1 },
    ])
      expectInvalidResponse(() => parseRedemption(envelope))
  })

  it('parses safe user log DTOs without requiring internal channel fields', () => {
    const page = parseLogPage({
      page: 1,
      page_size: 20,
      total: 1,
      items: [
        {
          id: 11,
          type: 2,
          token_name: 'app-key',
          model_name: 'gpt-4o',
          channel_name: 'OpenAI',
          prompt_tokens: 10,
          completion_tokens: 20,
          other:
            '{"frt":250,"cache_creation_tokens_12h":300,"cache_creation_ratio_12h":2.5}',
          quota: 300,
          use_time: 1,
          is_stream: true,
          content: '',
          created_at: 1_700_000_000,
        },
      ],
    })

    expect(page.items[0]).toMatchObject({
      type: 'consume',
      channel: 'OpenAI',
      latency: 1,
      first_token_latency: 0.25,
      request_mode: 'stream',
      tps: 20,
      cache_creation_tokens_12h: 300,
      cache_creation_ratio_12h: 2.5,
    })
    expect(
      parseLogPage({ page: 1, page_size: 20, total: 0, items: [] }).items
    ).toEqual([])
    expectInvalidResponse(() =>
      parseLogPage({
        page: 1,
        page_size: 20,
        total: 1,
        items: [{ id: 1, type: 2 }],
      })
    )
  })

  it('keeps the token id that marks rows written without a token', () => {
    const row = {
      id: 13,
      type: 2,
      token_name: 'Model test',
      model_name: 'gpt-4o',
      channel_name: 'OpenAI',
      prompt_tokens: 0,
      completion_tokens: 0,
      quota: 0,
      use_time: 0,
      is_stream: false,
      content: 'Model test',
      created_at: 1_700_000_000,
    }
    const parse = (item: Record<string, unknown>) =>
      parseLogPage({ page: 1, page_size: 20, total: 1, items: [item] }).items[0]

    expect(parse({ ...row, token_id: 0 })?.token_id).toBe(0)
    expect(parse({ ...row, token_id: 42 })?.token_id).toBe(42)
    expect(parse(row)).not.toHaveProperty('token_id')
    expectInvalidResponse(() => parse({ ...row, token_id: 'zero' }))
  })

  it('parses successful login records in the ordinary user log contract', () => {
    const page = parseLogPage({
      page: 1,
      page_size: 20,
      total: 1,
      items: [
        {
          id: 12,
          type: 7,
          token_name: '',
          model_name: '',
          channel_name: '',
          prompt_tokens: 0,
          completion_tokens: 0,
          quota: 0,
          use_time: 0,
          is_stream: false,
          content: 'Logged in',
          created_at: 1_700_000_000,
        },
      ],
    })

    expect(page.items[0]).toMatchObject({
      id: 12,
      type: 'login',
      content: 'Logged in',
      created: 1_700_000_000,
    })
  })

  it('maps audit rows to the view contract and rejects malformed shapes', () => {
    const row = {
      id: 45,
      event_id: 'evt-45',
      user_id: 7,
      username: 'admin',
      actor_role: 10,
      created_at: 1_700_000_000,
      category: 'operation',
      action: 'user.update',
      token_ref: '',
      auth_method: 'session',
      ip: '203.0.113.2',
      user_agent: 'Test Browser',
      method: 'PUT',
      route: '/api/user/:id',
      status: 200,
      success: true,
      request_id: 'req-45',
      content: 'Updated user alice',
      other: {
        op: {
          action: 'user.update',
          params: { username: 'alice', changed_fields: ['status'] },
        },
        root_info: { note: 'root only' },
      },
    }
    const page = parseAuditLogPage({
      page: 2,
      page_size: 20,
      total: 21,
      items: [row],
    })

    expect(page).toMatchObject({ page: 2, pageSize: 20, total: 21 })
    expect(page.items[0]).toEqual({
      event_id: 'evt-45',
      created_at: 1_700_000_000,
      category: 'operation',
      action: 'user.update',
      params: { username: 'alice', changed_fields: ['status'] },
      content: 'Updated user alice',
      actor: { id: 7, username: 'admin', role: 10, auth_method: 'session' },
      token_ref: '',
      request_id: 'req-45',
      ip: '203.0.113.2',
      user_agent: 'Test Browser',
      request: {
        method: 'PUT',
        route: '/api/user/:id',
        status: 200,
        success: true,
      },
    })
    // Only op.params crosses the contract; root-only metadata stays behind.
    expect(page.items[0]).not.toHaveProperty('other')

    const minimal = parseAuditLogPage({
      page: 1,
      page_size: 20,
      total: 1,
      items: [
        {
          event_id: 'evt-1',
          user_id: 3,
          actor_role: 0,
          created_at: 1,
          category: 'login',
          status: 0,
          success: true,
        },
      ],
    })
    expect(minimal.items[0]).toMatchObject({
      params: {},
      content: '',
      actor: { id: 3, username: '', role: null, auth_method: '' },
      request: { method: '', route: '', status: null, success: true },
    })

    // Rows written before the NewAPI-core rebuild keep their stored category.
    for (const category of ['system', 'consume']) {
      const legacy = parseAuditLogPage({
        page: 1,
        page_size: 20,
        total: 1,
        items: [{ ...row, category }],
      })
      expect(legacy.items[0].category).toBe(category)
    }

    for (const broken of [
      { ...row, category: '' },
      { ...row, category: 3 },
      { ...row, event_id: undefined },
      { ...row, success: 'true' },
      { ...row, actor_role: undefined },
      { ...row, other: { op: { params: ['password'] } } },
    ]) {
      expectInvalidResponse(() =>
        parseAuditLogPage({ page: 1, page_size: 20, total: 1, items: [broken] })
      )
    }
  })

  it('parses drawing logs, defaults optional fields, and keeps unknown statuses', () => {
    const page = parseDrawingLogPage({
      page: 1,
      page_size: 20,
      total: 1,
      items: [
        {
          id: 3,
          mj_id: '1719923456789',
          action: 'IMAGINE',
          prompt: 'a red fox',
          prompt_en: 'a red fox',
          status: 'SUCCESS',
          progress: '100%',
          fail_reason: '',
          image_url: 'https://cdn.example.com/fox.png',
          quota: 5000,
          submit_time: 1_700_000_000_000,
          finish_time: 1_700_000_060_000,
        },
      ],
    })

    expect(page.items[0]).toMatchObject({
      mj_id: '1719923456789',
      action: 'IMAGINE',
      status: 'SUCCESS',
      image_url: 'https://cdn.example.com/fox.png',
      video_url: '',
      submit_time: 1_700_000_000_000,
    })

    const futureStatus = parseDrawingLogPage({
      page: 1,
      page_size: 20,
      total: 1,
      items: [{ id: 4, status: 'BRAND_NEW_STATE', quota: 0 }],
    })
    expect(futureStatus.items[0]).toMatchObject({
      status: 'BRAND_NEW_STATE',
      quota: '0',
      finish_time: 0,
    })

    expect(
      parseDrawingLogPage({ page: 1, page_size: 20, total: 0, items: [] }).items
    ).toEqual([])
    expectInvalidResponse(() =>
      parseDrawingLogPage({
        page: 1,
        page_size: 20,
        total: 1,
        items: [{ mj_id: 'no-id' }],
      })
    )
  })

  it('parses relay task logs without result payloads and with omitempty result flags', () => {
    const page = parseTaskLogPage({
      page: 1,
      page_size: 20,
      total: 3,
      items: [
        {
          id: 9,
          task_id: 'kling-abc',
          platform: 'kling',
          action: 'VIDEO',
          status: 'SUCCESS',
          progress: '100%',
          fail_reason: '',
          result_url: '',
          quota: 12000,
          submit_time: 1_700_000_000,
          finish_time: 1_700_000_090,
          legacy_video_available: true,
        },
        {
          id: 10,
          task_id: 'sync-def',
          platform: 'doubao',
          action: 'IMAGE',
          status: 'SUCCESS',
          progress: '100%',
          quota: 0,
          submit_time: 1_700_000_100,
          result_discarded: true,
        },
        {
          id: 11,
          task_id: 'kling-ghi',
          platform: 'kling',
          action: 'VIDEO',
          status: 'FAILURE',
          progress: '0%',
          fail_reason: 'upstream timeout',
          quota: 0,
          submit_time: 1_700_000_200,
          finish_time: 0,
        },
      ],
    })

    expect(page.items[0]).toMatchObject({
      task_id: 'kling-abc',
      legacy_video_available: true,
      result_discarded: false,
    })
    expect(page.items[0]).not.toHaveProperty('result_url')
    expect(page.items[0]).not.toHaveProperty('data')
    expect(page.items[1]).toMatchObject({
      legacy_video_available: false,
      result_discarded: true,
    })
    expect(page.items[2]).toMatchObject({
      status: 'FAILURE',
      fail_reason: 'upstream timeout',
      legacy_video_available: false,
      result_discarded: false,
    })
    expectInvalidResponse(() =>
      parseTaskLogPage({
        page: 1,
        page_size: 20,
        total: 1,
        items: [{ task_id: 'missing-id' }],
      })
    )
    expectInvalidResponse(() =>
      parseTaskLogPage({
        page: 1,
        page_size: 20,
        total: 1,
        items: [{ id: 1, quota: 0, result_discarded: 'yes' }],
      })
    )
  })
})

const access = 'A'.repeat(42) + '_'
const contentUrl = (key: string) =>
  `https://gateway.example/v1/tasks/task_1/artifacts/${key}/content?access=${access}`

describe('task artifacts contract', () => {
  it('parses plugin artifacts, the legacy video URL and legacy Suno clips', () => {
    const result = parseTaskArtifactsResult({
      task_id: 'task_1',
      artifacts: [
        {
          key: 'video-1',
          type: 'video',
          mime_type: ' video/mp4 ',
          content_url: contentUrl('video-1'),
        },
        { key: 'cover', type: 'image', content_url: contentUrl('cover') },
      ],
      legacy_content_url: contentUrl('video'),
      legacy_audio_clips: [
        {
          clip_id: 'clip-1',
          title: 'Song',
          audio_url: '/song.mp3',
          image_url: 'javascript:alert(1)',
          image_large_url: '/cover.png',
          metadata: { tags: 'pop', duration: 125.4 },
        },
      ],
    })

    expect(result.artifacts).toEqual([
      {
        key: 'video-1',
        type: 'video',
        mime_type: 'video/mp4',
        content_url: contentUrl('video-1'),
      },
      { key: 'cover', type: 'image', content_url: contentUrl('cover') },
    ])
    expect(result.legacy_content_url).toBe(contentUrl('video'))
    expect(result.legacy_audio_clips).toEqual([
      {
        audio_url: 'http://localhost:3000/song.mp3',
        clip_id: 'clip-1',
        id: undefined,
        title: 'Song',
        tags: 'pop',
        duration: 125.4,
        image_url: 'http://localhost:3000/cover.png',
      },
    ])
  })

  it('rejects content URLs that are not signed gateway artifact URLs', () => {
    const invalid = [
      `javascript:alert(1)//v1/tasks/t/artifacts/a/content?access=${access}`,
      `https://user@gateway.example/v1/tasks/t/artifacts/a/content?access=${access}`,
      `https://gateway.example/v1/tasks/t/artifacts/a/content?access=${access}#x`,
      `https://gateway.example/v1/tasks/t/artifacts/a/content?access=${access}&x=1`,
      'https://gateway.example/v1/tasks/t/artifacts/a/content?access=short',
      `https://gateway.example/v1/tasks/t/other?access=${access}`,
      `/v1/tasks/t/artifacts/a/content?access=${access}`,
    ]
    for (const url of invalid) {
      expectInvalidResponse(() =>
        parseTaskArtifactsResult({
          task_id: 't',
          artifacts: [{ key: 'a', type: 'file', content_url: url }],
        })
      )
    }
  })

  it('rejects malformed artifact lists', () => {
    const item = { key: 'a', type: 'file', content_url: contentUrl('a') }
    const responses = [
      { task_id: 't' },
      { task_id: 't', artifacts: [{ ...item, type: 'archive' }] },
      { task_id: 't', artifacts: [{ ...item, key: '../a' }] },
      { task_id: 't', artifacts: [item, item] },
      { task_id: 't', artifacts: [{ ...item, mime_type: 'text/plain\r\nx' }] },
      { task_id: 't', artifacts: Array.from({ length: 65 }, () => item) },
      { task_id: 't', artifacts: [], legacy_audio_clips: 'not-a-list' },
    ]
    for (const response of responses) {
      expectInvalidResponse(() => parseTaskArtifactsResult(response))
    }
  })

  it('drops unsafe clips individually and caps the legacy list at 64 items', () => {
    const clips = [
      { audio_url: 'javascript:alert(1)', title: 'unsafe' },
      ...Array.from({ length: 65 }, (_, index) => ({
        audio_url: `/audio-${index}.mp3`,
        title: `clip-${index}`,
      })),
    ]
    const result = parseTaskArtifactsResult({
      task_id: 't',
      artifacts: [],
      legacy_audio_clips: clips,
    })
    expect(result.legacy_audio_clips).toHaveLength(64)
    expect(result.legacy_audio_clips?.[0]?.title).toBe('clip-0')
    expect(result.legacy_audio_clips?.at(-1)?.title).toBe('clip-63')
  })
})
