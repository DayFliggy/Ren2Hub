import { mount } from '@vue/test-utils'
import { describe, expect, it } from 'vitest'

import SignalDotMatrix from '@/components/home/hero/SignalDotMatrix.vue'

function tones(
  phase: 'idle' | 'gather' | 'hub_hold' | 'route' | 'respond' | 'settle',
  motionPaused = false
) {
  const wrapper = mount(SignalDotMatrix, {
    props: {
      phase,
      motionPaused,
      activeCapability: 'access',
      activeRequests: 1,
      targetCount: 1,
    },
  })
  const list = wrapper
    .findAll('.signal-dot-matrix__dot')
    .map((el) =>
      ['is-quiet', 'is-warm', 'is-accent', 'is-response'].find((cls) =>
        el.classes().includes(cls)
      )
    )
  const hasPausedClass = wrapper
    .get('.signal-dot-matrix')
    .classes()
    .includes('is-motion-paused')
  wrapper.unmount()
  return { list, hasPausedClass }
}

const countTone = (arr: (string | undefined)[], cls: string) =>
  arr.filter((t) => t === cls).length

describe('SignalDotMatrix phase patterns', () => {
  it('renders distinct patterns across all 6 phases and honors motionPaused', () => {
    const idle = tones('idle', true)
    const gather = tones('gather')
    const hubHold = tones('hub_hold')
    const route = tones('route')
    const respond = tones('respond')
    const settle = tones('settle')

    expect(idle.hasPausedClass).toBe(true)
    expect(countTone(idle.list, 'is-warm')).toBe(1)
    expect(countTone(gather.list, 'is-accent')).toBe(3)
    expect(countTone(hubHold.list, 'is-warm')).toBe(2)
    expect(countTone(route.list, 'is-warm')).toBe(6)
    expect(countTone(respond.list, 'is-response')).toBeGreaterThanOrEqual(3)
    expect(countTone(settle.list, 'is-warm')).toBe(3)
  })
})
