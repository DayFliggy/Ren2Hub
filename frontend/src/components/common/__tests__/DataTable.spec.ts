import { describe, expect, it, vi } from 'vitest'
import { mount } from '@vue/test-utils'
import { nextTick } from 'vue'

import DataTable from '@/components/common/DataTable.vue'
import i18n from '@/i18n'

describe('DataTable keyboard rows', () => {
  it('accepts a page-specific minimum table width', () => {
    const wrapper = mount(DataTable, {
      props: {
        columns: [{ key: 'name', label: 'Name' }],
        rows: [{ id: 1, name: 'Alpha' }],
        rowKey: 'id',
        minTableWidth: '1000px',
      },
      global: { plugins: [i18n] },
    })

    expect(
      wrapper.get('.data-table-header-clip table').attributes('style')
    ).toContain('min-width: 62.5rem')
    expect(
      wrapper.get('.data-table-body-viewport table').attributes('style')
    ).toContain('min-width: 62.5rem')
  })

  it('keeps scroll position when only a row value changes', async () => {
    const wrapper = mount(DataTable, {
      props: {
        columns: [{ key: 'name', label: 'Name' }],
        rows: [{ id: 1, name: 'Alpha' }],
        rowKey: 'id',
      },
      global: { plugins: [i18n] },
    })
    const body = wrapper.get('.data-table-body-viewport').element as HTMLElement
    const scrollTo = vi.fn()
    body.scrollTo = scrollTo
    await wrapper.setProps({ rows: [{ id: 1, name: 'Edited' }] })
    expect(scrollTo).not.toHaveBeenCalled()
    await wrapper.setProps({ rows: [{ id: 2, name: 'New row' }] })
    await nextTick()
    expect(scrollTo).toHaveBeenCalledWith({ top: 0 })
  })

  it('applies optional per-row visual classes', () => {
    const wrapper = mount(DataTable, {
      props: {
        columns: [{ key: 'name', label: 'Name' }],
        rows: [{ id: 1, name: 'Disabled' }],
        rowKey: 'id',
        rowClass: () => 'opacity-75',
      },
      global: { plugins: [i18n] },
    })

    expect(wrapper.get('tbody tr').classes()).toContain('opacity-75')
  })

  it('marks the ledger and selected rows without changing table structure', () => {
    const wrapper = mount(DataTable, {
      props: {
        columns: [{ key: 'name', label: 'Name' }],
        rows: [
          { id: 1, name: 'Selected' },
          { id: 2, name: 'Unselected' },
        ],
        rowKey: 'id',
        selectable: true,
        selected: [1],
      },
      global: { plugins: [i18n] },
    })

    expect(wrapper.attributes('data-handdrawn')).toBe('ledger')
    const rows = wrapper.findAll('tbody tr')
    expect(rows[0]?.attributes('data-selected')).toBe('true')
    expect(rows[1]?.attributes('data-selected')).toBeUndefined()
  })

  it('renders custom visual headers without replacing semantic labels', () => {
    const wrapper = mount(DataTable, {
      props: {
        columns: [{ key: 'name', label: 'Name' }],
        rows: [{ id: 1, name: 'Alpha' }],
        rowKey: 'id',
      },
      slots: {
        'header-name':
          '<button class="header-action" type="button">Refresh names</button>',
      },
      global: { plugins: [i18n] },
    })

    expect(wrapper.get('.data-table-header-clip .header-action').text()).toBe(
      'Refresh names'
    )
    expect(wrapper.get('.data-table-semantic-head th').text()).toBe('Name')
  })

  it('renders semantic group rows outside normal cells and selection', async () => {
    const rows = [
      { key: 'group:openai', name: 'OpenAI', group: true },
      { key: 'channel:1', name: 'Alpha', group: false },
    ]
    const wrapper = mount(DataTable, {
      props: {
        columns: [{ key: 'name', label: 'Name' }],
        rows,
        rowKey: 'key',
        selectable: true,
        rowClickable: true,
        selected: [],
        isGroupRow: (row: Record<string, unknown>) => row.group === true,
      },
      slots: {
        'group-row': '<span class="supplier-group">OpenAI channels</span>',
        'cell-name': '<span class="normal-cell">Channel cell</span>',
      },
      global: { plugins: [i18n] },
    })

    const group = wrapper.get('[data-table-group-row]')
    expect(group.get('th').attributes('scope')).toBe('rowgroup')
    expect(group.get('th').attributes('colspan')).toBe('2')
    expect(group.find('.normal-cell').exists()).toBe(false)
    expect(wrapper.findAll('.normal-cell')).toHaveLength(1)

    await group.trigger('click')
    expect(wrapper.emitted('row-click')).toBeUndefined()

    await wrapper.get('thead input[type="checkbox"]').setValue(true)
    expect(wrapper.emitted('update:selected')?.at(-1)?.[0]).toEqual([
      'channel:1',
    ])
  })

  it('uses explicit selection keys for collapsed or hidden data rows', async () => {
    const rows = [
      { key: 'group:openai', name: 'OpenAI', group: true },
      { key: 'channel:1', name: 'Alpha', group: false },
    ]
    const wrapper = mount(DataTable, {
      props: {
        columns: [{ key: 'name', label: 'Name' }],
        rows,
        rowKey: 'key',
        selectable: true,
        selected: [],
        selectionKeys: ['channel:1', 'channel:2'],
        isGroupRow: (row: Record<string, unknown>) => row.group === true,
      },
      global: { plugins: [i18n] },
    })

    await wrapper.get('thead input[type="checkbox"]').setValue(true)
    expect(wrapper.emitted('update:selected')?.at(-1)?.[0]).toEqual([
      'channel:1',
      'channel:2',
    ])

    await wrapper.setProps({ selectionDisabled: true })
    await wrapper.get('thead input[type="checkbox"]').setValue(false)
    expect(wrapper.emitted('update:selected')).toHaveLength(1)
  })

  it('merges or removes only the current page with merge-page selection', async () => {
    const wrapper = mount(DataTable, {
      props: {
        columns: [{ key: 'name', label: 'Name' }],
        rows: [
          { id: 'c', name: 'C' },
          { id: 'd', name: 'D' },
        ],
        rowKey: 'id',
        selectable: true,
        mergePageSelection: true,
        selected: ['a'],
        rowSelectionLabel: (row: Record<string, unknown>) =>
          `Choose ${String(row.name)}`,
      },
      global: { plugins: [i18n] },
    })
    const header = wrapper.get('thead input[type="checkbox"]')

    await header.setValue(true)
    expect(wrapper.emitted('update:selected')?.at(-1)?.[0]).toEqual([
      'a',
      'c',
      'd',
    ])

    await wrapper.setProps({ selected: ['a', 'c', 'd'] })
    await header.setValue(false)
    expect(wrapper.emitted('update:selected')?.at(-1)?.[0]).toEqual(['a'])
    expect(
      wrapper
        .findAll('tbody input[type="checkbox"]')
        .map((box) => box.attributes('aria-label'))
    ).toEqual(['Choose C', 'Choose D'])
  })

  it('keeps replacing the selection and numbering rows by default', async () => {
    const wrapper = mount(DataTable, {
      props: {
        columns: [{ key: 'name', label: 'Name' }],
        rows: [{ id: 'c', name: 'C' }],
        rowKey: 'id',
        selectable: true,
        selected: ['a'],
      },
      global: { plugins: [i18n] },
    })

    await wrapper.get('thead input[type="checkbox"]').setValue(true)
    expect(wrapper.emitted('update:selected')?.at(-1)?.[0]).toEqual(['c'])
    expect(
      wrapper.get('tbody input[type="checkbox"]').attributes('aria-label')
    ).toBe(i18n.global.t('common.selectRow', { index: 1 }))
  })

  it('hands programmatic header scrolling to the body viewport', async () => {
    const wrapper = mount(DataTable, {
      props: {
        columns: [
          { key: 'name', label: 'Name', width: '500px' },
          { key: 'status', label: 'Status', width: '500px' },
        ],
        rows: [{ id: 1, name: 'Alpha', status: 'Enabled' }],
        rowKey: 'id',
        minTableWidth: '1000px',
      },
      global: { plugins: [i18n] },
    })
    const header = wrapper.get('.data-table-header-clip')
    const body = wrapper.get('.data-table-body-viewport')
    Object.defineProperty(body.element, 'scrollWidth', {
      configurable: true,
      value: 1000,
    })
    Object.defineProperty(body.element, 'clientWidth', {
      configurable: true,
      value: 600,
    })
    ;(header.element as HTMLElement).scrollLeft = 240

    await header.trigger('scroll')

    expect((header.element as HTMLElement).scrollLeft).toBe(0)
    expect((body.element as HTMLElement).scrollLeft).toBe(240)
  })

  it('activates clickable rows with Enter and Space but ignores child controls', async () => {
    const wrapper = mount(DataTable, {
      props: {
        columns: [{ key: 'name', label: 'Name' }],
        rows: [{ id: 1, name: 'Alpha' }],
        rowKey: 'id',
        rowClickable: true,
      },
      slots: {
        'cell-name': '<button class="child-control">Child</button>',
      },
      global: { plugins: [i18n] },
    })
    const row = wrapper.get('tbody tr')

    await row.trigger('keydown', { key: 'Enter' })
    await row.trigger('keydown', { key: ' ' })
    expect(wrapper.emitted('row-click')).toHaveLength(2)

    await wrapper.get('.child-control').trigger('keydown', { key: 'Enter' })
    expect(wrapper.emitted('row-click')).toHaveLength(2)
  })

  it('keeps single clicks inert for double-click-only rows', async () => {
    const wrapper = mount(DataTable, {
      props: {
        columns: [{ key: 'name', label: 'Name' }],
        rows: [{ id: 1, name: 'Alpha' }],
        rowKey: 'id',
        rowDblclickable: true,
      },
      slots: {
        'cell-name': '<button class="child-control">Child</button>',
      },
      global: { plugins: [i18n] },
    })
    const row = wrapper.get('tbody tr')

    await row.trigger('click')
    expect(wrapper.emitted('row-click')).toBeUndefined()
    expect(wrapper.emitted('row-dblclick')).toBeUndefined()

    await row.trigger('dblclick')
    await row.trigger('keydown', { key: 'Enter' })
    await row.trigger('keydown', { key: ' ' })
    expect(wrapper.emitted('row-dblclick')).toHaveLength(3)

    await wrapper.get('.child-control').trigger('keydown', { key: 'Enter' })
    expect(wrapper.emitted('row-dblclick')).toHaveLength(3)
  })

  it('keeps mouse click hints separate from keyboard activation', async () => {
    const wrapper = mount(DataTable, {
      props: {
        columns: [{ key: 'name', label: 'Name' }],
        rows: [{ id: 1, name: 'Alpha' }],
        rowKey: 'id',
        rowClickable: true,
        rowDblclickable: true,
      },
      global: { plugins: [i18n] },
    })
    const row = wrapper.get('tbody tr')

    await row.trigger('click')
    expect(wrapper.emitted('row-click')).toHaveLength(1)

    await row.trigger('keydown', { key: 'Enter' })
    expect(wrapper.emitted('row-dblclick')).toHaveLength(1)
  })

  it('ignores clicks originating from interactive child controls on clickable rows', async () => {
    const wrapper = mount(DataTable, {
      props: {
        columns: [{ key: 'name', label: 'Name' }],
        rows: [{ id: 1, name: 'Alpha' }],
        rowKey: 'id',
        rowClickable: true,
      },
      slots: {
        'cell-name': '<button class="child-control">Child</button>',
      },
      global: { plugins: [i18n] },
    })

    await wrapper.get('.child-control').trigger('click')
    expect(wrapper.emitted('row-click')).toBeUndefined()

    await wrapper.get('tbody tr td').trigger('click')
    expect(wrapper.emitted('row-click')).toHaveLength(1)

    const getSelection = vi
      .spyOn(window, 'getSelection')
      .mockReturnValue({ toString: () => 'Alpha' } as Selection)
    await wrapper.get('tbody tr td').trigger('click')
    expect(wrapper.emitted('row-click')).toHaveLength(1)
    getSelection.mockRestore()
  })
})
