import { flushPromises, mount, type VueWrapper } from '@vue/test-utils'
import { beforeEach, describe, expect, it, vi } from 'vitest'
import { defineComponent } from 'vue'
import { createMemoryHistory, createRouter } from 'vue-router'
import RelayAccountsView from './RelayAccountsView.vue'
import AccountUpstreamPricing from './AccountUpstreamPricing.vue'
import { useLinkedAccountEditor } from './accountEditor'
import type { RelayAccount } from './api'

const api = vi.hoisted(() => ({ list: vi.fn(), keys: vi.fn(), importKey: vi.fn(), bind: vi.fn(), unbind: vi.fn(), save: vi.fn(), reorder: vi.fn(), getById: vi.fn(), getGroups: vi.fn() }))
vi.mock('./api', async importOriginal => ({ ...await importOriginal<typeof import('./api')>(), relayAPI: api }))
vi.mock('@/api/admin/accounts', async importOriginal => ({ ...await importOriginal<typeof import('@/api/admin/accounts')>(), getById: api.getById, list: vi.fn().mockResolvedValue({ items: [{ id: 9, name: '已保存完整 Key', platform: 'openai' }] }) }))
vi.mock('@/api/admin/groups', async importOriginal => ({ ...await importOriginal<typeof import('@/api/admin/groups')>(), getAll: api.getGroups }))

const relay: RelayAccount = {
  id: 1, name: '测试站登录', provider: 'newapi', base_url: 'https://relay.example.com', user_id: '42',
  recharge_url: '', pinned: true, sort_order: 0, low_balance: '5', revision: 1, has_credential: true,
  wallet_balance: '12', wallet_checked_at: null, wallet_attempt_at: null, wallet_error: '', next_wallet_at: '',
  bindings: [{ account_id: 7, name: 'Key A', platform: 'openai', remote_key_id: '11' }, { account_id: 8, name: 'Key B', platform: 'openai', remote_key_id: '12' }],
}
const PricingStub = defineComponent({ props: ['accountId'], emits: ['changed'], template: '<div data-pricing>{{ accountId }}</div>' })
const button = (wrapper: VueWrapper, label: string) => wrapper.findAll('button').find(b => b.text() === label)!
async function routerAt(path: string) {
  const router = createRouter({ history: createMemoryHistory(), routes: [{ path: '/admin/relay-accounts', component: { template: '<div />' } }, { path: '/admin/accounts', component: { template: '<div />' } }] })
  await router.push(path); await router.isReady(); return router
}
beforeEach(() => {
  vi.clearAllMocks()
  api.list.mockResolvedValue([relay, { ...relay, id: 2, name: '另一登录', bindings: [] }])
  api.keys.mockResolvedValue({ items: [{ id: '13', name: 'Key C', group: 'discount', group_id: '', status: 'active' }], total: 1, page: 1 })
  api.importKey.mockResolvedValue({ account_id: 9, existing: false })
  api.bind.mockResolvedValue(undefined); api.unbind.mockResolvedValue(undefined)
  api.getGroups.mockResolvedValue([])
})

describe('station logins and per-Key account settings', () => {
  it('loads all cached Key pages and preselects confirmed account mappings', async () => {
    api.keys.mockImplementation((_id, page) => Promise.resolve({ items: [{ id: page === 1 ? '11' : '12', name: `Key ${page}`, group: 'paid', group_id: '', status: 'active' }], page, total: 51, checked_at: '2026-12-06T00:00:00Z' }))
    const router = await routerAt('/admin/relay-accounts')
    const wrapper = mount(RelayAccountsView, { global: { plugins: [router], stubs: { AppLayout: { template: '<div><slot /></div>' } } } })
    await flushPromises()
    expect(wrapper.findAll('tbody tr')).toHaveLength(2)
    expect(wrapper.findAll('tbody select').map(s => (s.element as HTMLSelectElement).value)).toEqual(['7', '8'])
    expect(api.keys).toHaveBeenCalledWith(1, 2, expect.any(AbortSignal), false)
    expect(wrapper.text()).toContain('每小时更新')
    await button(wrapper, '刷新 Key').trigger('click'); await flushPromises()
    expect(api.keys).toHaveBeenCalledWith(1, 1, expect.any(AbortSignal), true)
    wrapper.unmount()
  })

  it('persists drag ordering and notifies the header wallet', async () => {
    api.reorder.mockResolvedValue(undefined)
    const changed = vi.fn(); window.addEventListener('relay-wallet-order-changed', changed)
    const router = await routerAt('/admin/relay-accounts')
    const wrapper = mount(RelayAccountsView, { global: { plugins: [router], stubs: { AppLayout: { template: '<div><slot /></div>' } } } })
    await flushPromises()
    const cards = wrapper.findAll('aside button')
    await cards[1]!.trigger('dragstart'); await cards[0]!.trigger('drop'); await flushPromises()
    expect(api.reorder).toHaveBeenCalledWith([2, 1]); expect(changed).toHaveBeenCalledTimes(1)
    window.removeEventListener('relay-wallet-order-changed', changed); wrapper.unmount()
  })

	it('lets users supplement a masked Key and clears it when switching stations', async () => {
		api.keys.mockResolvedValue({ items: [{ id: '13', name: 'Key C', group: 'discount', group_id: '', status: 'active', key_hint: 'abcd********wxyz', key_format: 'masked' }], total: 1, page: 1 })
		const router = await routerAt('/admin/relay-accounts')
		const wrapper = mount(RelayAccountsView, { global: { plugins: [router], stubs: { AppLayout: { template: '<div><slot /></div>' } } } })
		await flushPromises()
		expect(api.keys).toHaveBeenCalledWith(1, 1, expect.any(AbortSignal), false)
		await button(wrapper, '添加为账号').trigger('click'); await flushPromises()
		expect(wrapper.text()).toContain('abcd********wxyz')
		await wrapper.get('input[type="password"]').setValue('sk-abcd-synthetic-wxyz')
		await wrapper.get('form').trigger('submit'); await flushPromises()
		expect(api.importKey).toHaveBeenCalledWith(1, '13', expect.objectContaining({ api_key: 'sk-abcd-synthetic-wxyz' }))
		expect(wrapper.find('input[type="password"]').exists()).toBe(false)
		await button(wrapper, '添加为账号').trigger('click'); await flushPromises()
		expect((wrapper.get('input[type="password"]').element as HTMLInputElement).value).toBe('')
		await wrapper.get('input[type="password"]').setValue('sk-abcd-another-wxyz')
		await wrapper.findAll('aside button')[1]!.trigger('click'); await flushPromises()
		expect(wrapper.find('input[type="password"]').exists()).toBe(false)
		wrapper.unmount()
	})

	it('confirms a selected remote Key using an existing account credential', async () => {
		const router = await routerAt('/admin/relay-accounts?tab=bindings')
		const wrapper = mount(RelayAccountsView, { global: { plugins: [router], stubs: { AppLayout: { template: '<div><slot /></div>' } } } })
		await flushPromises()
		expect(wrapper.get('nav').text()).not.toContain('关联 Key 账号')
		const selects = wrapper.findAll('select')
		await selects[0]!.setValue(9)
		await button(wrapper, '绑定').trigger('click'); await flushPromises()
		expect(api.bind).toHaveBeenCalledWith(1, 9, '13')
		wrapper.unmount()
	})
  it('imports a Key with its own zero multiplier and keeps the Key list open', async () => {
    const router = await routerAt('/admin/relay-accounts')
    const wrapper = mount(RelayAccountsView, { global: { plugins: [router], stubs: { AppLayout: { template: '<div><slot /></div>' } } } })
    await flushPromises()
    expect(wrapper.get('nav').text()).not.toContain('上游定价')
    expect(api.keys).toHaveBeenCalledWith(1, 1, expect.any(AbortSignal), false)
    await button(wrapper, '添加为账号').trigger('click'); await flushPromises()
    const rate = wrapper.findAll('label').find(l => l.text().startsWith('账号统计倍率'))!.get('input')
    await rate.setValue(0)
    await wrapper.get('form').trigger('submit'); await flushPromises()
    expect(api.importKey).toHaveBeenCalledWith(1, '13', expect.objectContaining({ rate_multiplier: 0, rate_sync_enabled: true }))
    expect(router.currentRoute.value.path).toBe('/admin/relay-accounts')
    expect(wrapper.get('a[href="/admin/accounts?edit_account=9"]').text()).toContain('账号设置')
    expect(api.save).not.toHaveBeenCalled()
    wrapper.unmount()
  })

  it('imports Claude Keys into the platform used by existing Claude groups', async () => {
    api.getGroups.mockResolvedValue([{ id: 27, name: 'Claude 本地组', platform: 'anthropic' }, { id: 28, name: 'OpenAI 本地组', platform: 'openai' }])
    const router = await routerAt('/admin/relay-accounts')
    const wrapper = mount(RelayAccountsView, { global: { plugins: [router], stubs: { AppLayout: { template: '<div><slot /></div>' } } } })
    await flushPromises()
    expect(api.keys).toHaveBeenCalledWith(1, 1, expect.any(AbortSignal), false)
    await button(wrapper, '添加为账号').trigger('click'); await flushPromises()
    await wrapper.findAll('select').find(select => select.find('option[value="anthropic"]').exists())!.setValue('anthropic')
    const groups = wrapper.get('select[multiple]')
    expect(groups.text()).toContain('Claude 本地组'); expect(groups.text()).not.toContain('OpenAI 本地组')
    await groups.setValue(['27'])
    await wrapper.get('form').trigger('submit'); await flushPromises()
    expect(api.importKey).toHaveBeenCalledWith(1, '13', expect.objectContaining({ platform: 'anthropic', group_ids: [27] }))
    wrapper.unmount()
  })

  it('links each associated Key to its own settings instead of station pricing', async () => {
    const router = await routerAt('/admin/relay-accounts?tab=bindings')
    const wrapper = mount(RelayAccountsView, { global: { plugins: [router], stubs: { AppLayout: { template: '<div><slot /></div>' } } } })
    await flushPromises()
    expect(wrapper.findAll('a').filter(a => a.text() === '账号设置 / 倍率').map(a => a.attributes('href'))).toEqual(['/admin/accounts?edit_account=7', '/admin/accounts?edit_account=8'])
    wrapper.unmount()
  })

  it('keeps pricing separate for sibling Keys when one binding changes', async () => {
    const router = await routerAt('/admin/accounts')
    const options = { global: { plugins: [router], stubs: { UpstreamPricingPanel: PricingStub } } }
    const first = mount(AccountUpstreamPricing, { props: { accountId: 7 }, ...options })
    const second = mount(AccountUpstreamPricing, { props: { accountId: 8 }, ...options })
    await flushPromises()
    const secondPanel = second.getComponent(PricingStub).vm
    expect(first.get('[data-pricing]').text()).toBe('7')
    expect(second.get('[data-pricing]').text()).toBe('8')
    await first.get('select').setValue(2)
    await button(first, '保存绑定').trigger('click'); await flushPromises()
    expect(api.bind).toHaveBeenCalledWith(2, 7)
    expect(second.getComponent(PricingStub).vm).toBe(secondPanel)
    await first.get('select').setValue(0)
    await button(first, '保存绑定').trigger('click'); await flushPromises()
    expect(api.unbind).toHaveBeenCalledWith(2, 7)
    expect(first.find('[data-pricing]').exists()).toBe(false)
    expect(second.get('[data-pricing]').text()).toBe('8')
    first.unmount(); second.unmount()
  })

  it('opens the linked account once and preserves unrelated route filters', async () => {
    const router = await routerAt('/admin/accounts?edit_account=8&platform=openai')
    api.getById.mockResolvedValue({ id: 8, name: 'Key B', rate_multiplier: 0.25 })
    const open = vi.fn(); const failed = vi.fn()
    const host = defineComponent({ setup() { useLinkedAccountEditor(open, failed); return () => null } })
    const wrapper = mount(host, { global: { plugins: [router] } }); await flushPromises()
    expect(api.getById).toHaveBeenCalledWith(8)
    expect(open).toHaveBeenCalledWith(expect.objectContaining({ id: 8, rate_multiplier: 0.25 }))
    expect(router.currentRoute.value.query).toEqual({ platform: 'openai' })
    expect(open).toHaveBeenCalledTimes(1); expect(failed).not.toHaveBeenCalled()
    wrapper.unmount()
  })
})
