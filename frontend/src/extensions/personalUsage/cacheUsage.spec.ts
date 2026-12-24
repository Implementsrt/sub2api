import { flushPromises, mount } from '@vue/test-utils'
import { defineComponent, h, ref } from 'vue'
import { createI18n } from 'vue-i18n'
import { describe, expect, it, vi } from 'vitest'
import CacheExtraCost from './CacheExtraCost.vue'
import CachePageCounts from './CachePageCounts.vue'
import CacheTodaySummary from './CacheTodaySummary.vue'
import { useCachePageFilter } from './cacheUsage'
import type { CacheDrop } from './index'

const { get } = vi.hoisted(() => ({ get: vi.fn() }))
vi.mock('@/api/client', () => ({ apiClient: { get } }))

const i18n = () => createI18n({ legacy: false, locale: 'zh', messages: { zh: { common: { close: '关闭' } } } })

describe('cache usage costs', () => {
  it('renders a compact red amount without a text label', () => {
    const wrapper = mount(CacheExtraCost, { props: { amount: .00414 }, global: { plugins: [i18n()] } })
    expect(wrapper.text()).toBe('+$0.0041')
    expect(wrapper.classes()).toContain('text-red-600')
  })

  it('counts and filters the loaded page with cache drop taking precedence', async () => {
    const page = ref([
      { id: 1, cache_shortfall_tokens: 2300 },
      { id: 2, cache_drop: {} as CacheDrop, cache_shortfall_tokens: 2000 },
      { id: 3 },
    ])
    const wrapper = mount(defineComponent({
      components: { CachePageCounts },
      setup: () => ({ page, ...useCachePageFilter(page) }),
      template: '<CachePageCounts v-model="cachePageFilter" :rows="page" /><p>{{ visibleCacheRows.map(row => row.id).join() }}</p>',
    }), { global: { plugins: [i18n()] } })
    expect(wrapper.findAll('button').map(button => button.text())).toEqual(['异常 1', '掉缓存 1'])
    await wrapper.findAll('button')[0].trigger('click')
    expect(wrapper.get('p').text()).toBe('1')
    await wrapper.findAll('button')[1].trigger('click')
    expect(wrapper.get('p').text()).toBe('2')
    page.value = [{ id: 4 }, { id: 5, cache_shortfall_tokens: 1300 }]
    await flushPromises()
    expect(wrapper.get('p').text()).toBe('4,5')
  })

  it('opens account and model details from the short daily total', async () => {
    const totals = { extra_cost: .38, anomalies: 1, drops: 0, unpriced: 0 }
    get.mockResolvedValueOnce({ data: {
      ...totals, groups: [{ ...totals, account_id: 7, account_name: '浮生', model: 'gpt' }],
    } }).mockResolvedValueOnce({ data: {
      items: [{ id: 2, created_at: '2026-12-14T01:05:00Z', cache_shortfall_tokens: 2300, cache_extra_cost: .00414 }],
      page: 1, page_size: 20, total: 1,
    } })
    const wrapper = mount(CacheTodaySummary, {
      props: { admin: true, refresh: 0 },
      slots: { 'page-counts': () => h(CachePageCounts, { modelValue: null, rows: [{ cache_drop: {} as CacheDrop }] }) },
      global: { plugins: [i18n()] },
    })
    await flushPromises()
    expect(wrapper.get('section > div').findAll('button').map(button => button.text())).toEqual(['+$0.38', '异常 0', '掉缓存 1'])
    await wrapper.get('button').trigger('click')
    expect(wrapper.get('summary').text()).toContain('浮生')
    await wrapper.get('details button').trigger('click')
    await flushPromises()
    expect(get).toHaveBeenLastCalledWith('/admin/usage/cache-today', expect.objectContaining({
      params: { account_id: 7, model: 'gpt', page: 1, page_size: 20 },
    }))
    expect(wrapper.get('li').text()).toContain('-2.3k·异常')
    expect(wrapper.get('li').text()).toContain('+$0.0041')
  })
})
