import { describe, expect, it } from 'vitest'

import {
  applyBatchModelRedirect,
  dedupeBatchKeys,
  detectModelMappingCycle,
  findMissingMappingModels,
  resolveExposedModelTargets,
  isValidStatusCodeMapping,
  isVertexRegionValidJsonWithDefault,
  parseVertexJsonFiles,
  reconcileBoundPluginModels,
} from '../channelModelMapping'

describe('channelModelMapping', () => {
  it('reconciles models when binding and unbinding New API (type 60) task plugins while preserving manual models of the same name', () => {
    const plugins = [
      { key: 'kling', models: ['manual-shared', 'kling-v1', 'kling-v2'] },
      { key: 'vidu', models: ['vidu-1', 'kling-v2'] },
    ]

    // Bind kling over existing manual models: only newly added models enter autoAdded
    const afterBindOne = reconcileBoundPluginModels(
      'gpt-4o,manual-shared',
      [],
      ['kling'],
      plugins,
      []
    )
    expect(afterBindOne.models).toBe('gpt-4o,manual-shared,kling-v1,kling-v2')
    expect(afterBindOne.autoAdded).toEqual(['kling-v1', 'kling-v2'])

    // Bind vidu alongside kling
    const afterBindTwo = reconcileBoundPluginModels(
      afterBindOne.models,
      ['kling'],
      ['kling', 'vidu'],
      plugins,
      afterBindOne.autoAdded
    )
    expect(afterBindTwo.models).toBe(
      'gpt-4o,manual-shared,kling-v1,kling-v2,vidu-1'
    )
    expect(afterBindTwo.autoAdded).toEqual(['kling-v1', 'kling-v2', 'vidu-1'])

    // Unbind kling while keeping vidu: removes kling-v1, keeps shared kling-v2 AND manual-shared
    const afterUnbindKling = reconcileBoundPluginModels(
      afterBindTwo.models,
      ['kling', 'vidu'],
      ['vidu'],
      plugins,
      afterBindTwo.autoAdded
    )
    expect(afterUnbindKling.models).toBe('gpt-4o,manual-shared,kling-v2,vidu-1')

    // Unbind vidu too: manual-shared and gpt-4o remain intact
    const afterUnbindAll = reconcileBoundPluginModels(
      afterUnbindKling.models,
      ['vidu'],
      [],
      plugins,
      afterUnbindKling.autoAdded
    )
    expect(afterUnbindAll.models).toBe('gpt-4o,manual-shared')
    expect(afterUnbindAll.autoAdded).toEqual([])
  })

  it('finds mapping source aliases missing from models', () => {
    expect(
      findMissingMappingModels(
        'upstream-m,gpt-4o',
        JSON.stringify({
          'local-alias': 'upstream-m',
          'gpt-4o': 'gpt-4o-2024-08-06',
          'another-alias': 'upstream-m',
        })
      )
    ).toEqual(['local-alias', 'another-alias'])

    expect(findMissingMappingModels('gpt-4o', '{bad json')).toEqual([])
  })

  it('resolves exposed models and final mapping targets while ignoring stale aliases, intermediates, and cycles', () => {
    expect(
      resolveExposedModelTargets(
        'direct-model, alias-a, alias-hop, cycle-a, self-map, __proto__',
        '{"alias-a":"  FLUX-Pro ","alias-hop":"mid-image","mid-image":"final-chat","stale-alias":"removed-image","cycle-a":"cycle-b","cycle-b":"cycle-a","self-map":"self-map","__proto__":"proto-target"}'
      )
    ).toEqual([
      'direct-model',
      'alias-a',
      'FLUX-Pro',
      'alias-hop',
      'final-chat',
      'cycle-a',
      'self-map',
      '__proto__',
      'proto-target',
    ])
    expect(resolveExposedModelTargets('gpt-5', '{bad json')).toEqual(['gpt-5'])
    expect(
      resolveExposedModelTargets('gpt-5', JSON.stringify({ invalid: 123 }))
    ).toEqual(['gpt-5'])
    expect(resolveExposedModelTargets('', JSON.stringify({ a: 'b' }))).toEqual(
      []
    )
  })

  it('detects multi-hop mapping cycles while allowing direct self-mappings', () => {
    expect(detectModelMappingCycle({ a: 'a' })).toBeNull()
    expect(detectModelMappingCycle({ a: 'b', b: 'c' })).toBeNull()
    expect(detectModelMappingCycle({ 'p/m': 'm', m: 'p/m' })).toEqual([
      'p/m',
      'm',
    ])
  })

  it('generates batch model redirects without overwriting existing conflicts or creating cycles', () => {
    const added = applyBatchModelRedirect('m', '', 'add_prefix', 'p/')
    expect(added.addedCount).toBe(1)
    expect(added.conflictCount).toBe(0)
    expect(added.cycleCount).toBe(0)
    expect(added.models).toBe('m,p/m')
    expect(JSON.parse(added.modelMapping)).toEqual({ 'p/m': 'm' })

    // Stripping the same prefix afterwards would create m -> p/m -> m cycle; must be skipped
    const reversed = applyBatchModelRedirect(
      added.models,
      added.modelMapping,
      'strip_prefix',
      'p/'
    )
    expect(reversed.addedCount).toBe(0)
    expect(reversed.cycleCount).toBe(1)
    expect(JSON.parse(reversed.modelMapping)).toEqual({ 'p/m': 'm' })

    // Existing alias pointing to another target must not be silently overwritten
    const conflicted = applyBatchModelRedirect(
      'gpt-4o',
      JSON.stringify({ 'pro/gpt-4o': 'custom-target' }),
      'add_prefix',
      'pro/'
    )
    expect(conflicted.addedCount).toBe(0)
    expect(conflicted.conflictCount).toBe(1)
    expect(JSON.parse(conflicted.modelMapping)).toEqual({
      'pro/gpt-4o': 'custom-target',
    })
  })

  it('deduplicates batch keys for line-separated and key-order-normalized Vertex JSON arrays', () => {
    const lineRes = dedupeBatchKeys('sk-1\n\nsk-2\nsk-1\n  sk-2  \nsk-3')
    expect(lineRes).toEqual({
      value: 'sk-1\nsk-2\nsk-3',
      removedCount: 2,
      totalCount: 3,
    })

    const vertexRes = dedupeBatchKeys(
      JSON.stringify([
        { a: 1, b: 2 },
        { b: 2, a: 1 },
        { a: 1, b: 3 },
      ]),
      true
    )
    expect(vertexRes.removedCount).toBe(1)
    expect(vertexRes.totalCount).toBe(2)
    expect(JSON.parse(vertexRes.value)).toHaveLength(2)
  })

  it('validates status code mapping, Vertex region JSON with default, and multiple Vertex JSON files', () => {
    expect(isValidStatusCodeMapping('')).toBe(true)
    expect(isValidStatusCodeMapping('{"400": "500", "429": 503}')).toBe(true)
    expect(isValidStatusCodeMapping('{"abc": "500"}')).toBe(false)
    expect(isValidStatusCodeMapping('{"400": "999"}')).toBe(false)

    expect(isVertexRegionValidJsonWithDefault('global')).toBe(false)
    expect(isVertexRegionValidJsonWithDefault('{}')).toBe(false)
    expect(
      isVertexRegionValidJsonWithDefault('{"default":"us-central1"}')
    ).toBe(true)

    const merged = parseVertexJsonFiles([
      '{"project_id":"p1"}',
      '{"project_id":"p2"}',
    ])
    expect(merged.ok).toBe(true)
    if (merged.ok) {
      expect(merged.count).toBe(2)
      expect(JSON.parse(merged.json)).toEqual([
        { project_id: 'p1' },
        { project_id: 'p2' },
      ])
    }

    const bad = parseVertexJsonFiles(['{"project_id":"p1"}', '{broken'])
    expect(bad).toEqual({ ok: false, errorIndex: 1 })
  })
})
