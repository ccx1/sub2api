import { beforeEach, describe, expect, it, vi } from 'vitest'
import { flushPromises, mount } from '@vue/test-utils'

import RedeemView from '../RedeemView.vue'

const { listRedeemCodes, generateRedeemCodes, batchUpdateRedeemCodes, getAllGroups, showSuccess, showError, showInfo } =
  vi.hoisted(() => ({
    listRedeemCodes: vi.fn(),
    generateRedeemCodes: vi.fn(),
    batchUpdateRedeemCodes: vi.fn(),
    getAllGroups: vi.fn(),
    showSuccess: vi.fn(),
    showError: vi.fn(),
    showInfo: vi.fn()
  }))

vi.mock('@/api/admin', () => ({
  adminAPI: {
    redeem: {
      list: listRedeemCodes,
      generate: generateRedeemCodes,
      delete: vi.fn(),
      batchDelete: vi.fn(),
      batchUpdate: batchUpdateRedeemCodes,
      exportCodes: vi.fn()
    },
    groups: {
      getAll: getAllGroups
    }
  }
}))

vi.mock('@/stores/app', () => ({
  useAppStore: () => ({
    showSuccess,
    showError,
    showInfo
  })
}))

vi.mock('@/composables/useClipboard', () => ({
  useClipboard: () => ({
    copyToClipboard: vi.fn()
  })
}))

vi.mock('vue-i18n', async () => {
  const actual = await vi.importActual<typeof import('vue-i18n')>('vue-i18n')
  return {
    ...actual,
    useI18n: () => ({
      t: (key: string, params?: { count?: number }) => key === 'redeem.drawChanceCount' ? `${params?.count} 次` : key
    })
  }
})

const DataTableStub = {
  props: ['columns', 'data'],
  template: `
    <table>
      <thead>
        <tr>
          <th v-for="column in columns" :key="column.key">
            <slot :name="'header-' + column.key" :column="column">{{ column.label }}</slot>
          </th>
        </tr>
      </thead>
      <tbody>
        <tr v-for="row in data" :key="row.id">
          <td v-for="column in columns" :key="column.key">
            <slot :name="'cell-' + column.key" :row="row" :value="row[column.key]">
              {{ row[column.key] }}
            </slot>
          </td>
        </tr>
      </tbody>
    </table>
  `
}

const SelectStub = {
  props: ['modelValue', 'options'],
  emits: ['update:modelValue', 'change'],
  setup(props: { options: Array<{ value: unknown; label: string }> }, { emit }: { emit: (event: string, ...args: unknown[]) => void }) {
    const onChange = (event: Event) => {
      const raw = (event.target as HTMLSelectElement).value
      const option = props.options.find((item) => String(item.value ?? '') === raw)
      const value = option ? option.value : raw
      emit('update:modelValue', value)
      emit('change', value, option ?? null)
    }
    return { onChange }
  },
  template: `
    <select v-bind="$attrs" :value="modelValue ?? ''" @change="onChange">
      <option v-for="option in options" :key="String(option.value ?? '')" :value="option.value ?? ''">
        {{ option.label }}
      </option>
    </select>
  `
}

describe('admin RedeemView batch update', () => {
  beforeEach(() => {
    localStorage.clear()
    document.body.innerHTML = ''

    listRedeemCodes.mockReset()
    generateRedeemCodes.mockReset()
    batchUpdateRedeemCodes.mockReset()
    getAllGroups.mockReset()
    showSuccess.mockReset()
    showError.mockReset()
    showInfo.mockReset()

    listRedeemCodes.mockResolvedValue({
      items: [
        {
          id: 1,
          code: 'CODE-1',
          type: 'balance',
          value: 10,
          status: 'unused',
          used_by: null,
          used_at: null,
          created_at: '2026-01-01T00:00:00Z',
          expires_at: null
        },
        {
          id: 2,
          code: 'CODE-2',
          type: 'balance',
          value: 20,
          status: 'unused',
          used_by: null,
          used_at: null,
          created_at: '2026-01-01T00:00:00Z',
          expires_at: null
        }
      ],
      total: 2,
      page: 1,
      page_size: 20,
      pages: 1
    })
    batchUpdateRedeemCodes.mockResolvedValue({ updated: 1, message: 'ok' })
    getAllGroups.mockResolvedValue([])
  })

  function mountForGeneration() {
    return mount(RedeemView, {
      global: {
        stubs: {
          AppLayout: { template: '<div><slot /></div>' },
          TablePageLayout: { template: '<div><slot name="filters" /><slot name="table" /><slot name="pagination" /></div>' },
          DataTable: DataTableStub, Pagination: true, ConfirmDialog: true, Select: SelectStub,
          GroupBadge: true, GroupOptionItem: true, Icon: true, Teleport: true
        }
      }
    })
  }

  async function openLotteryGeneration() {
    const wrapper = mountForGeneration()
    await flushPromises()
    await wrapper.findAll('button').find(button => button.text() === 'admin.redeem.generateCodes')!.trigger('click')
    await wrapper.get('[data-test="generate-code-type"]').setValue('lottery_chances')
    return wrapper
  }

  it('generates and filters lottery chance codes, displaying counts without currency', async () => {
    const code = { id: 22, code: 'CHANCES-CODE', type: 'lottery_chances', value: 7, status: 'unused' }
    generateRedeemCodes.mockResolvedValue([code])
    const wrapper = await openLotteryGeneration()
    const input = wrapper.get('[data-test="generate-code-value"]')
    expect(input.attributes()).toMatchObject({ min: '1', max: '10000', step: '1' })
    expect(wrapper.text()).toContain('admin.redeem.chancesPerCode')
    await input.setValue('7')
    listRedeemCodes.mockResolvedValue({ items: [code], total: 1, page: 1, page_size: 20, pages: 1 })
    await wrapper.get('[data-test="generate-code-form"]').trigger('submit')
    await flushPromises()
    expect(generateRedeemCodes).toHaveBeenCalledWith(1, 'lottery_chances', 7, undefined, undefined, undefined)
    const row = wrapper.get('tbody tr')
    expect(row.text()).toContain('admin.redeem.types.lottery_chances')
    expect(row.text()).toContain('7 次')
    expect(row.text()).not.toContain('$')
    expect((wrapper.get('textarea[readonly]').element as HTMLTextAreaElement).value).toBe('CHANCES-CODE')
    expect(wrapper.text()).toContain('admin.redeem.chancesPerCode: 7 次')
    await wrapper.findAll('select')[0].setValue('lottery_chances')
    await flushPromises()
    expect(listRedeemCodes).toHaveBeenLastCalledWith(1, 20, expect.objectContaining({ type: 'lottery_chances' }), expect.anything())
    wrapper.unmount()
  })

  it.each(['0', '-1', '1.5', '10001', ''])('rejects invalid draw chances per code (%s) before generation', async value => {
    const wrapper = await openLotteryGeneration()
    await wrapper.get('[data-test="generate-code-value"]').setValue(value)
    await wrapper.get('[data-test="generate-code-form"]').trigger('submit')
    await flushPromises()
    expect(generateRedeemCodes).not.toHaveBeenCalled()
    expect(showError).toHaveBeenCalledWith('admin.redeem.invalidLotteryChances')
    wrapper.unmount()
  })

  it('submits only checked fields for selected redeem codes', async () => {
    const wrapper = mount(RedeemView, {
      attachTo: document.body,
      global: {
        stubs: {
          AppLayout: { template: '<div><slot /></div>' },
          TablePageLayout: {
            template: '<div><slot name="filters" /><slot name="table" /><slot name="pagination" /></div>'
          },
          DataTable: DataTableStub,
          Pagination: true,
          ConfirmDialog: true,
          Select: SelectStub,
          GroupBadge: true,
          GroupOptionItem: true,
          Icon: true,
          Teleport: true
        }
      }
    })

    await flushPromises()
    await wrapper.findAll('[data-test="select-code"]')[0].setValue(true)
    await wrapper.get('[data-test="batch-update-open"]').trigger('click')
    await flushPromises()

    await wrapper.get('[data-test="batch-field-status"]').setValue(true)
    await wrapper.get('[data-test="batch-status-select"]').setValue('disabled')
    await wrapper.get('[data-test="batch-field-notes"]').setValue(true)
    await wrapper.get('[data-test="batch-notes-input"]').setValue('maintenance')
    await wrapper.get('[data-test="batch-update-form"]').trigger('submit')
    await flushPromises()

    expect(batchUpdateRedeemCodes).toHaveBeenCalledWith([1], {
      status: 'disabled',
      notes: 'maintenance'
    })
    expect(showSuccess).toHaveBeenCalledWith('admin.redeem.batchUpdateSuccess')
  })

  it('formats lottery balance history with source labels and dollar amounts', async () => {
    listRedeemCodes.mockResolvedValue({
      items: [
        { id: 11, code: 'LOTTERY-D-123', type: 'lottery_reward', value: 0.2, status: 'used', used_by: 7, used_at: '2026-11-27T00:00:00Z', created_at: '2026-11-27T00:00:00Z' },
        { id: 12, code: 'LOTTERY-E-456', type: 'lottery_exchange', value: 1, status: 'used', used_by: 7, used_at: '2026-11-27T00:00:00Z', created_at: '2026-11-27T00:00:00Z' },
        { id: 13, code: 'LOTTERY-P-789', type: 'lottery_purchase', value: -0.00000001, status: 'used', used_by: 7, used_at: '2026-11-27T00:00:00Z', created_at: '2026-11-27T00:00:00Z' }
      ],
      total: 3, page: 1, page_size: 20, pages: 1
    })
    const wrapper = mount(RedeemView, {
      global: {
        stubs: {
          AppLayout: { template: '<div><slot /></div>' },
          TablePageLayout: { template: '<div><slot name="filters" /><slot name="table" /><slot name="pagination" /></div>' },
          DataTable: DataTableStub, Pagination: true, ConfirmDialog: true, Select: SelectStub,
          GroupBadge: true, GroupOptionItem: true, Icon: true, Teleport: true
        }
      }
    })
    await flushPromises()
    const rows = wrapper.findAll('tbody tr')
    expect(rows[0].text()).toContain('admin.redeem.types.lottery_reward')
    expect(rows[2].text()).toContain('admin.redeem.types.lottery_purchase')
    expect(rows[2].text()).toContain('-$0.00000001')
    expect(rows[2].text()).toContain('LOTTERY-P-789')
    expect(rows[2].findAll('button')).toHaveLength(0)
    expect(rows[0].text()).toContain('$0.20')
    expect(rows[0].text()).toContain('LOTTERY-D-123')
    expect(rows[1].text()).toContain('admin.redeem.types.lottery_exchange')
    expect(rows[1].text()).toContain('$1.00')
    expect(rows[1].text()).toContain('LOTTERY-E-456')
    wrapper.unmount()
  })
})
