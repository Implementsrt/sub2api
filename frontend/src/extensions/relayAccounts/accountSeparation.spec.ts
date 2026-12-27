import { flushPromises, mount, type VueWrapper } from '@vue/test-utils'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { defineComponent } from 'vue'
import { createMemoryHistory, createRouter } from 'vue-router'
import RelayAccountsView from './RelayAccountsView.vue'
import AccountUpstreamPricing from './AccountUpstreamPricing.vue'
import { useLinkedAccountEditor } from './accountEditor'
import type { RelayAccount } from './api'
import BaseDialog from '@/components/common/BaseDialog.vue'
import ProxySelector from '@/components/common/ProxySelector.vue'
import { relayWalletChangedEvent } from './walletEvents'

const api = vi.hoisted(() => ({ list: vi.fn(), keys: vi.fn(), reveal: vi.fn(), importKey: vi.fn(), bind: vi.fn(), unbind: vi.fn(), delete: vi.fn(), save: vi.fn(), refresh: vi.fn(), reorder: vi.fn(), getById: vi.fn(), getGroups: vi.fn(), getProxies: vi.fn(), localAccounts: vi.fn() }))
vi.mock('./api', async importOriginal => ({ ...await importOriginal<typeof import('./api')>(), relayAPI: api }))
vi.mock('@/api/admin/accounts', async importOriginal => ({ ...await importOriginal<typeof import('@/api/admin/accounts')>(), getById: api.getById, list: api.localAccounts }))
vi.mock('@/api/admin/groups', async importOriginal => ({ ...await importOriginal<typeof import('@/api/admin/groups')>(), getAll: api.getGroups }))
vi.mock('@/api/admin/proxies', async importOriginal => ({ ...await importOriginal<typeof import('@/api/admin/proxies')>(), getAllWithCount: api.getProxies }))
vi.mock('@/components/common/ProxySelector.vue', () => ({
  default: defineComponent({ name: 'ProxySelector', props: ['modelValue', 'proxies', 'disabled'], emits: ['update:modelValue'], template: '<div />' }),
}))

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
  api.delete.mockResolvedValue(undefined)
  api.getGroups.mockResolvedValue([{ id: 28, name: 'OpenAI 本地组', platform: 'openai', status: 'active' }])
  api.getProxies.mockResolvedValue([])
  api.localAccounts.mockResolvedValue({ items: [{ id: 9, name: '已保存完整 Key', platform: 'openai' }], pages: 1 })
})
afterEach(() => vi.useRealTimers())

describe('station logins and per-Key account settings', () => {
  it('saves adjacent moves for all stations and keeps selection on a failed save', async () => {
    const hidden = { ...relay, id: 2, name: '隐藏站点', pinned: false, sort_order: 1, bindings: [] }
    const last = { ...relay, id: 3, name: '末尾站点', sort_order: 2, bindings: [] }
    const initial = [relay, hidden, last]
    api.list.mockResolvedValue(initial)
    api.reorder.mockImplementationOnce(async () => {
      api.list.mockResolvedValue([{ ...hidden, sort_order: 0 }, { ...relay, sort_order: 1 }, last])
    }).mockRejectedValueOnce(new Error('顺序保存失败'))
    const router = await routerAt('/admin/relay-accounts?relay=1')
    const wrapper = mount(RelayAccountsView, { global: { plugins: [router], stubs: { AppLayout: { template: '<div><slot /></div>' } } } })
    await flushPromises()
    const stationOrder = () => wrapper.findAll('aside button[aria-current]').map(b => b.get('.truncate').text())
    expect(wrapper.get('[aria-label="上移 测试站登录"]').attributes('disabled')).toBeDefined()
    expect(wrapper.get('[aria-label="下移 末尾站点"]').attributes('disabled')).toBeDefined()

    await wrapper.get('[aria-label="上移 隐藏站点"]').trigger('click')
    await flushPromises()
    expect(api.reorder).toHaveBeenNthCalledWith(1, [2, 1, 3])
    expect(stationOrder()).toEqual(['隐藏站点', '测试站登录', '末尾站点'])
    expect(wrapper.get('aside button[aria-current="true"]').text()).toContain('测试站登录')

    await wrapper.get('[aria-label="下移 隐藏站点"]').trigger('click')
    await flushPromises()
    expect(api.reorder).toHaveBeenNthCalledWith(2, [1, 2, 3])
    expect(stationOrder()).toEqual(['隐藏站点', '测试站登录', '末尾站点'])
    expect(wrapper.get('[role="alert"]').text()).toBe('顺序保存失败')
    expect(api.save).not.toHaveBeenCalled()
    wrapper.unmount()
  })

  it('shows saved wallet failures and the result of a manual refresh in place', async () => {
    const attempt = '2026-12-07T11:49:04Z'
    const message = '/api/user/self · HTTP 401 · 上游身份验证失败'
    api.list.mockResolvedValue([{ ...relay, wallet_attempt_at: attempt, wallet_error: message }])
    let rejectRefresh!: (error: Error) => void
    api.refresh.mockImplementationOnce(() => new Promise((_, reject) => { rejectRefresh = reject }))
    const router = await routerAt('/admin/relay-accounts?relay=1')
    const wrapper = mount(RelayAccountsView, { global: { plugins: [router], stubs: { AppLayout: { template: '<div><slot /></div>' }, teleport: true } } })
    await flushPromises()
    const result = wrapper.get('[aria-label="余额同步结果"]')
    expect(result.text()).toContain(message)
    expect(result.text()).toContain('最近尝试')
    await button(wrapper, '刷新余额').trigger('click')
    expect(result.text()).toContain('正在查询余额')
    rejectRefresh(new Error('余额接口连接超时'))
    await flushPromises()
    expect(result.text()).toContain('余额同步失败')
    expect(result.text()).toContain('余额接口连接超时')

    const recovered = { ...relay, wallet_attempt_at: attempt, wallet_checked_at: attempt }
    api.refresh.mockResolvedValueOnce(recovered)
    api.list.mockResolvedValue([recovered])
    await button(wrapper, '刷新余额').trigger('click'); await flushPromises()
    expect(result.text()).toContain('余额同步成功')
    expect(result.text()).not.toContain('余额接口连接超时')
    wrapper.unmount()
  })
  it('requires unbinding before deleting a station login', async () => {
    const router = await routerAt('/admin/relay-accounts?tab=sync')
    const wrapper = mount(RelayAccountsView, { global: { plugins: [router], stubs: { AppLayout: { template: '<div><slot /></div>' }, teleport: true } } })
    await flushPromises()
    await button(wrapper, '删除').trigger('click'); await flushPromises()
    expect(wrapper.text()).toContain('请先解除全部绑定后再删除')
    expect(wrapper.get('table').exists()).toBe(true)
    expect(wrapper.find('[role="dialog"]').exists()).toBe(false)
    expect(api.delete).not.toHaveBeenCalled()
    expect(api.unbind).not.toHaveBeenCalled()
    wrapper.unmount()
  })

  it('deletes an unbound login after confirmation and selects the next station', async () => {
    const changed = vi.fn(); window.addEventListener('relay-deleted', changed)
    const router = await routerAt('/admin/relay-accounts?relay=2')
    const wrapper = mount(RelayAccountsView, { global: { plugins: [router], stubs: { AppLayout: { template: '<div><slot /></div>' }, teleport: true } } })
    await flushPromises()
    await button(wrapper, '删除').trigger('click'); await flushPromises()
    expect(wrapper.get('[role="dialog"]').text()).toContain('另一登录')
    await button(wrapper, '取消').trigger('click'); await flushPromises()
    expect(api.delete).not.toHaveBeenCalled()
    await button(wrapper, '删除').trigger('click'); await flushPromises()
    // An older list response must not reintroduce a successfully deleted login.
    api.list.mockResolvedValue([relay, { ...relay, id: 2, name: '另一登录', bindings: [] }])
    await button(wrapper, '确认删除').trigger('click'); await flushPromises()
    expect(api.delete).toHaveBeenCalledWith(2, 1)
    expect(changed).toHaveBeenCalledTimes(1)
    expect((changed.mock.calls[0]![0] as CustomEvent).detail).toBe(2)
    expect(wrapper.find('[role="dialog"]').exists()).toBe(false)
    expect(wrapper.findAll('aside button[aria-current]')).toHaveLength(1)
    expect(wrapper.text()).toContain('中转站账号已删除')
    expect(api.keys).toHaveBeenLastCalledWith(1, 1, expect.any(AbortSignal), false)
    window.removeEventListener('relay-deleted', changed); wrapper.unmount()
  })

  it('retains the login and shows the error when the server rejects deletion', async () => {
    api.list.mockResolvedValue([{ ...relay, bindings: [] }])
    api.delete.mockRejectedValueOnce(new Error('请先解除全部 Key 绑定后再删除中转站账号'))
    const router = await routerAt('/admin/relay-accounts')
    const wrapper = mount(RelayAccountsView, { global: { plugins: [router], stubs: { AppLayout: { template: '<div><slot /></div>' }, teleport: true } } })
    await flushPromises()
    await button(wrapper, '删除').trigger('click'); await flushPromises()
    await button(wrapper, '确认删除').trigger('click'); await flushPromises()
    expect(wrapper.get('[role="dialog"]').text()).toContain('请先解除全部 Key 绑定')
    expect(wrapper.findAll('aside button[aria-current]')).toHaveLength(1)
    wrapper.unmount()
  })

  it('opens the empty add form after deleting the last login', async () => {
    api.list.mockResolvedValueOnce([{ ...relay, bindings: [] }]).mockResolvedValue([])
    const router = await routerAt('/admin/relay-accounts')
    const wrapper = mount(RelayAccountsView, { global: { plugins: [router], stubs: { AppLayout: { template: '<div><slot /></div>' }, teleport: true } } })
    await flushPromises()
    await button(wrapper, '删除').trigger('click'); await flushPromises()
    await button(wrapper, '确认删除').trigger('click'); await flushPromises()
    expect(wrapper.findAll('aside button[aria-current]')).toHaveLength(0)
    expect(wrapper.get('form').text()).toContain('充值页面')
    expect(wrapper.text()).toContain('中转站账号已删除')
    wrapper.unmount()
  })
  it('saves the pinned choice immediately while preserving other unsaved form edits', async () => {
    api.save.mockResolvedValue({ ...relay, pinned: false, revision: 2 })
    const changed = vi.fn(); window.addEventListener(relayWalletChangedEvent, changed)
    const router = await routerAt('/admin/relay-accounts')
    const wrapper = mount(RelayAccountsView, { global: { plugins: [router], stubs: { AppLayout: { template: '<div><slot /></div>' } } } })
    await flushPromises()
    await button(wrapper, '编辑').trigger('click')
    const name = wrapper.get('input[maxlength="120"]')
    await name.setValue('尚未保存的名字')
    await wrapper.get('input[type="checkbox"]').setValue(false); await flushPromises()
    expect(api.save).toHaveBeenCalledWith(1, expect.objectContaining({ name: relay.name, pinned: false, token: '', revision: 1 }))
    expect((name.element as HTMLInputElement).value).toBe('尚未保存的名字')
    expect(wrapper.get('form').exists()).toBe(true)
    expect(changed).toHaveBeenCalledTimes(1)
    expect((changed.mock.calls[0]![0] as CustomEvent).detail).toMatchObject({ id: 1, pinned: false, revision: 2 })
    api.save.mockRejectedValueOnce(new Error('保存失败'))
    await wrapper.get('input[type="checkbox"]').setValue(true); await flushPromises()
    expect((wrapper.get('input[type="checkbox"]').element as HTMLInputElement).checked).toBe(false)
    expect(changed).toHaveBeenCalledTimes(1)
    window.removeEventListener(relayWalletChangedEvent, changed); wrapper.unmount()
  })

  it('toggles another station from the sidebar without switching the station being edited', async () => {
    const other = { ...relay, id: 2, name: '另一登录', bindings: [] }
    api.save.mockResolvedValueOnce({ ...other, pinned: false, revision: 2 })
    api.save.mockRejectedValueOnce(new Error('保存失败'))
    api.save.mockResolvedValueOnce({ ...other, pinned: true, revision: 3 })
    const changed = vi.fn()
    window.addEventListener(relayWalletChangedEvent, changed)
    const router = await routerAt('/admin/relay-accounts')
    const wrapper = mount(RelayAccountsView, { global: { plugins: [router], stubs: { AppLayout: { template: '<div><slot /></div>' } } } })
    await flushPromises()
    await button(wrapper, '编辑').trigger('click')
    const name = wrapper.get<HTMLInputElement>('input[maxlength="120"]')
    await name.setValue('尚未保存的名字')
    await wrapper.get('[aria-label="隐藏顶部余额：另一登录"]').trigger('click')
    await flushPromises()
    expect(api.save).toHaveBeenCalledWith(2, expect.objectContaining({ name: '另一登录', pinned: false, token: '', revision: 1 }))
    expect(name.element.value).toBe('尚未保存的名字')
    expect(wrapper.get<HTMLInputElement>('input[type="checkbox"]').element.checked).toBe(true)
    expect(changed).toHaveBeenCalledTimes(1)
    expect((changed.mock.calls[0]![0] as CustomEvent).detail).toMatchObject({ id: 2, pinned: false, revision: 2 })

    const show = wrapper.get('[aria-label="显示顶部余额：另一登录"]')
    await show.trigger('click')
    await flushPromises()
    expect(wrapper.get('[role="alert"]').text()).toContain('保存失败')
    expect(changed).toHaveBeenCalledTimes(1)
    await show.trigger('click')
    await flushPromises()
    expect(api.save).toHaveBeenLastCalledWith(2, expect.objectContaining({ pinned: true, revision: 2 }))
    expect(wrapper.get('[aria-label="隐藏顶部余额：另一登录"]').text()).toBe('隐藏')
    window.removeEventListener(relayWalletChangedEvent, changed)
    wrapper.unmount()
  })

  it('avoids repeating platform and current station in binding options', async () => {
    const currentBinding = { ...relay.bindings[0]!, name: '奶龙 · gemini', platform: 'gemini' }
    const otherBinding = { ...currentBinding, account_id: 9, name: '另一个账号' }
    api.list.mockResolvedValue([
      { ...relay, name: '奶龙', bindings: [currentBinding] },
      { ...relay, id: 2, name: '另一登录', bindings: [otherBinding] },
    ])
    api.keys.mockResolvedValue({ items: [{ id: '11', name: 'Gemini Key', status: 'active' }], total: 1, page: 1 })
    api.localAccounts.mockResolvedValue({ items: [{ id: 9, name: otherBinding.name, platform: otherBinding.platform }], pages: 1 })
    const router = await routerAt('/admin/relay-accounts')
    const wrapper = mount(RelayAccountsView, { global: { plugins: [router], stubs: { AppLayout: { template: '<div><slot /></div>' } } } })
    await flushPromises()
    const options = wrapper.get('tbody select').findAll('option')
    expect(options.find(option => option.element.value === '7')?.text()).toBe('奶龙 · gemini')
    expect(options.find(option => option.element.value === '9')?.text()).toBe('另一个账号 · gemini · 已绑定 另一登录')
    wrapper.unmount()
  })

  it('keeps only account settings for already bound Keys', async () => {
    api.keys.mockResolvedValue({ items: [{ id: '11', name: 'Key A', status: 'active' }, { id: '13', name: 'Key C', status: 'active' }], total: 2, page: 1 })
    const router = await routerAt('/admin/relay-accounts')
    const wrapper = mount(RelayAccountsView, { global: { plugins: [router], stubs: { AppLayout: { template: '<div><slot /></div>' } } } })
    await flushPromises()
    const rows = wrapper.findAll('tbody tr')
    expect(rows[0]!.text()).toContain('账号设置 / 倍率')
    expect(rows[0]!.text()).not.toContain('添加为账号')
    expect(rows[1]!.text()).toContain('添加为账号')
    expect(wrapper.text()).not.toContain('再次打开')
    wrapper.unmount()
  })
  it('loads all cached Key pages and preselects confirmed account mappings', async () => {
    api.keys.mockImplementation((_id, page) => Promise.resolve({ items: [{ id: page === 1 ? '11' : '12', name: `Key ${page}`, group: 'paid', group_id: '', status: 'active' }], page, total: 51, checked_at: '2026-12-06T00:00:00Z' }))
    const router = await routerAt('/admin/relay-accounts')
    const wrapper = mount(RelayAccountsView, { global: { plugins: [router], stubs: { AppLayout: { template: '<div><slot /></div>' } } } })
    await flushPromises()
    expect(wrapper.findAll('tbody tr')).toHaveLength(2)
    expect(wrapper.findAll('tbody select').map(s => (s.element as HTMLSelectElement).value)).toEqual(['7', '8'])
    expect(api.keys).toHaveBeenCalledWith(1, 2, expect.any(AbortSignal), false)
    expect(wrapper.text()).not.toContain('Key 与分组保存在本地')
    await button(wrapper, '刷新 Key').trigger('click'); await flushPromises()
    expect(api.keys).toHaveBeenCalledWith(1, 1, expect.any(AbortSignal), true)
    wrapper.unmount()
  })

  it('lists every local API Key account without a search box or manager drag controls', async () => {
    api.localAccounts.mockImplementation(page => Promise.resolve({ items: [{ id: page === 1 ? 9 : 109, name: `本地账号 ${page}`, platform: 'openai' }], pages: 2 }))
    const router = await routerAt('/admin/relay-accounts')
    const wrapper = mount(RelayAccountsView, { global: { plugins: [router], stubs: { AppLayout: { template: '<div><slot /></div>' } } } })
    await flushPromises()
    expect(wrapper.find('input').exists()).toBe(false)
    expect(wrapper.text()).not.toContain('搜索账号')
    expect(wrapper.find('aside [draggable]').exists()).toBe(false)
    expect(wrapper.get('tbody select').text()).toContain('本地账号 2')
    expect(api.localAccounts).toHaveBeenCalledWith(2, 100, { type: 'apikey', lite: 'true' }, expect.objectContaining({ signal: expect.any(AbortSignal) }))
    wrapper.unmount()
  })

  it('preserves detail height and reuses cached rows when switching stations', async () => {
    const router = await routerAt('/admin/relay-accounts')
    const wrapper = mount(RelayAccountsView, { global: { plugins: [router], stubs: { AppLayout: { template: '<div><slot /></div>' } } } })
    await flushPromises()
    const section = wrapper.get('section')
    vi.spyOn(section.element, 'getBoundingClientRect').mockReturnValue({ height: 1400 } as DOMRect)
    let finishSecond!: (value: unknown) => void
    api.keys.mockImplementationOnce(() => new Promise(resolve => { finishSecond = resolve }))
    await wrapper.findAll('aside button[aria-current]')[1]!.trigger('click'); await flushPromises()
    expect((section.element as HTMLElement).style.minHeight).toBe('1400px')
    api.keys.mockImplementationOnce(() => new Promise(() => {}))
    await wrapper.findAll('aside button[aria-current]')[0]!.trigger('click'); await flushPromises()
    expect(wrapper.get('tbody').text()).toContain('Key C')
    finishSecond({ items: [{ id: '99', name: '另一站的过期响应' }], total: 1, page: 1 }); await flushPromises()
    expect(wrapper.get('tbody').text()).not.toContain('过期响应')
    wrapper.unmount()
  })

  it('reveals Keys only in a dialog and clears them on close and timeout', async () => {
    vi.useFakeTimers()
    api.reveal.mockResolvedValue('sk-synthetic-dialog-test')
    const router = await routerAt('/admin/relay-accounts')
    const wrapper = mount(RelayAccountsView, { global: { plugins: [router], stubs: { AppLayout: { template: '<div><slot /></div>' }, teleport: true } } })
    await flushPromises()
    await button(wrapper, '查看 Key').trigger('click'); await flushPromises()
    expect(wrapper.get('[role="dialog"] code').text()).toBe('sk-synthetic-dialog-test')
    expect(wrapper.get('section').text()).not.toContain('sk-synthetic-dialog-test')
    document.dispatchEvent(new KeyboardEvent('keydown', { key: 'Escape' })); await flushPromises()
    expect(wrapper.getComponent(BaseDialog).props('show')).toBe(false)
    expect(wrapper.text()).not.toContain('sk-synthetic-dialog-test')
    await button(wrapper, '查看 Key').trigger('click'); await flushPromises()
    await vi.advanceTimersByTimeAsync(60000); await flushPromises()
    expect(wrapper.getComponent(BaseDialog).props('show')).toBe(false)
    expect(wrapper.text()).not.toContain('sk-synthetic-dialog-test')
    wrapper.unmount()
  })

  it.each([false, true])('uses the newest usable proxy unless explicitly cleared (clear=%s)', async clear => {
    api.getProxies.mockRejectedValueOnce(new Error('代理读取失败')).mockResolvedValueOnce([
      { id: 4, status: 'active', created_at: '2026-01-01T00:00:00Z' },
      { id: 5, status: 'active', created_at: '2026-02-01T00:00:00Z' },
      { id: 6, status: 'active', created_at: '2026-03-01T00:00:00Z', quality_status: 'failed' },
    ])
    const router = await routerAt('/admin/relay-accounts')
    const wrapper = mount(RelayAccountsView, { global: { plugins: [router], stubs: { AppLayout: { template: '<div><slot /></div>' } } } })
    await flushPromises()
    await button(wrapper, '添加为账号').trigger('click'); await flushPromises()
    expect(button(wrapper, '导入并绑定').attributes('disabled')).toBeDefined()
    await wrapper.get('form').trigger('submit')
    expect(api.importKey).not.toHaveBeenCalled()
    await button(wrapper, '重试').trigger('click'); await flushPromises()
    const proxy = wrapper.getComponent(ProxySelector)
    expect(proxy.props('modelValue')).toBe(5)
    if (clear) proxy.vm.$emit('update:modelValue', null)
    await wrapper.get('form').trigger('submit'); await flushPromises()
    expect(api.importKey).toHaveBeenCalledWith(1, '13', expect.objectContaining({ proxy_id: clear ? null : 5 }))
    wrapper.unmount()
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
		await wrapper.findAll('aside button[aria-current]')[1]!.trigger('click'); await flushPromises()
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

  it('preselects the latest eligible Claude group when changing the import platform', async () => {
    api.getGroups.mockResolvedValue([
      { id: 27, name: 'default', platform: 'anthropic', status: 'active', created_at: '2026-02-01T00:00:00Z' },
      { id: 26, name: 'Claude 自选组', platform: 'anthropic', status: 'active', created_at: '2026-01-01T00:00:00Z' },
      { id: 29, name: 'Claude OAuth 组', platform: 'anthropic', status: 'active', require_oauth_only: true, created_at: '2026-03-01T00:00:00Z' },
      { id: 28, name: 'OpenAI 本地组', platform: 'openai', status: 'active' },
    ])
    const router = await routerAt('/admin/relay-accounts')
    const wrapper = mount(RelayAccountsView, { global: { plugins: [router], stubs: { AppLayout: { template: '<div><slot /></div>' } } } })
    await flushPromises()
    expect(api.keys).toHaveBeenCalledWith(1, 1, expect.any(AbortSignal), false)
    await button(wrapper, '添加为账号').trigger('click'); await flushPromises()
    await wrapper.findAll('select').find(select => select.find('option[value="anthropic"]').exists())!.setValue('anthropic')
    const groups = wrapper.get('select[multiple]')
    expect(groups.text()).toContain('default')
    expect(groups.text()).not.toContain('OpenAI 本地组')
    expect(groups.text()).not.toContain('Claude OAuth 组')
    expect(Array.from((groups.element as HTMLSelectElement).selectedOptions, option => option.value)).toEqual(['27'])
    await groups.setValue(['26'])
    await wrapper.get('form').trigger('submit'); await flushPromises()
    expect(api.importKey).toHaveBeenCalledWith(1, '13', expect.objectContaining({ platform: 'anthropic', group_ids: [26] }))
    wrapper.unmount()
  })

  it('blocks import until local groups load and an eligible group is selected', async () => {
    api.getGroups.mockRejectedValueOnce(new Error('分组读取失败'))
    const router = await routerAt('/admin/relay-accounts')
    const wrapper = mount(RelayAccountsView, { global: { plugins: [router], stubs: { AppLayout: { template: '<div><slot /></div>' } } } })
    await flushPromises()
    await button(wrapper, '添加为账号').trigger('click'); await flushPromises()
    expect(button(wrapper, '导入并绑定').attributes('disabled')).toBeDefined()
    await wrapper.get('form').trigger('submit')
    expect(api.importKey).not.toHaveBeenCalled()
    await button(wrapper, '重试分组').trigger('click'); await flushPromises()
    const groups = wrapper.get('select[multiple]')
    await groups.setValue([])
    expect(button(wrapper, '导入并绑定').attributes('disabled')).toBeDefined()
    await wrapper.get('form').trigger('submit')
    expect(api.importKey).not.toHaveBeenCalled()
    wrapper.unmount()
  })

  it('links each associated Key to its own settings instead of station pricing', async () => {
    api.keys.mockResolvedValue({ items: [{ id: '11', name: 'Key A' }, { id: '12', name: 'Key B' }], total: 2, page: 1 })
    const router = await routerAt('/admin/relay-accounts?tab=bindings')
    const wrapper = mount(RelayAccountsView, { global: { plugins: [router], stubs: { AppLayout: { template: '<div><slot /></div>' } } } })
    await flushPromises()
    expect(wrapper.findAll('a').filter(a => a.text() === '账号设置 / 倍率').map(a => a.attributes('href'))).toEqual(['/admin/accounts?edit_account=7', '/admin/accounts?edit_account=8'])
    expect(wrapper.findAll('tbody tr').every(row => row.findAll('td')[4]!.find('a').exists())).toBe(true)
    expect(wrapper.findAll('tbody tr').every(row => !row.findAll('td')[3]!.find('a').exists())).toBe(true)
    wrapper.unmount()
  })

  it('shows update times on station cards and keeps only compact controls above the Key table', async () => {
    api.list.mockResolvedValue([{ ...relay, wallet_checked_at: '2026-12-06T00:32:51Z', bindings: [{ ...relay.bindings[0]!, pricing_ready: true, pricing_group: 'synthetic-price-group' }] }])
    api.keys.mockResolvedValue({ items: [{ id: '11', name: 'Key A', key_hint: 'abcd********wxyz' }], total: 1, page: 1, checked_at: '2026-12-06T00:32:51Z' })
    const router = await routerAt('/admin/relay-accounts')
    const wrapper = mount(RelayAccountsView, { global: { plugins: [router], stubs: { AppLayout: { template: '<div><slot /></div>' } } } })
    await flushPromises()
    expect(wrapper.get('aside time').attributes('datetime')).toBe('2026-12-06T00:32:51Z')
    expect(wrapper.get('nav').findAll('button').map(b => b.text())).toEqual(['上游 Key', '同步状态', '编辑', '刷新余额', '删除'])
    expect(wrapper.get('nav a').text()).toContain('前往充值')
    expect(wrapper.get('section').text()).not.toContain('多个 Key 共用此钱包')
    expect(wrapper.text()).not.toContain('Key 与分组保存在本地')
    expect(wrapper.get('tbody').text()).not.toContain('abcd********wxyz')
    expect(wrapper.get('tbody').text()).not.toContain('已匹配定价')
    wrapper.unmount()
  })

  it('turns the matching binding into a red unbind button and requires confirmation', async () => {
    api.keys.mockResolvedValue({ items: [{ id: '11', name: 'Key A' }], total: 1, page: 1 })
    const router = await routerAt('/admin/relay-accounts')
    const wrapper = mount(RelayAccountsView, { global: { plugins: [router], stubs: { AppLayout: { template: '<div><slot /></div>' }, teleport: true } } })
    await flushPromises()
    const row = wrapper.get('tbody tr'); const select = row.get('select')
    expect(button(wrapper, '解绑').classes()).toContain('btn-danger')
    await select.setValue(9)
    expect(row.text()).toContain('绑定'); expect(row.find('button.btn-danger').exists()).toBe(false)
    await select.setValue(7); await button(wrapper, '解绑').trigger('click'); await flushPromises()
    expect(wrapper.get('[role="dialog"]').text()).toContain('确认解除本地账号“Key A”')
    expect(api.unbind).not.toHaveBeenCalled()
    await button(wrapper, '取消').trigger('click'); await flushPromises()
    expect(api.unbind).not.toHaveBeenCalled()
    await button(wrapper, '解绑').trigger('click'); await flushPromises()
    api.list.mockResolvedValue([{ ...relay, bindings: [relay.bindings[1]!] }])
    await button(wrapper, '确认解绑').trigger('click'); await flushPromises()
    expect(api.unbind).toHaveBeenCalledTimes(1); expect(api.unbind).toHaveBeenCalledWith(1, 7)
    expect(wrapper.find('[role="dialog"]').exists()).toBe(false)
    expect(row.find('button.btn-danger').exists()).toBe(false)
    wrapper.unmount()
  })

  it('normalizes upstream statuses and labels only confirmed bindings with the account platform', async () => {
    api.list.mockResolvedValue([{ ...relay, bindings: [{ ...relay.bindings[0]!, platform: 'gemini' }] }])
    api.keys.mockResolvedValue({ items: ['1', '2', 'active', 'disabled'].map((status, index) => ({ id: String(11 + index), name: `Key ${index}`, status })), total: 4, page: 1 })
    const router = await routerAt('/admin/relay-accounts')
    const wrapper = mount(RelayAccountsView, { global: { plugins: [router], stubs: { AppLayout: { template: '<div><slot /></div>' } } } })
    await flushPromises()
    const rows = wrapper.findAll('tbody tr'); const statuses = rows.map(row => row.findAll('td')[2]!.get('span'))
    expect(statuses.map(status => status.text())).toEqual(['启用', '禁用', '启用', '禁用'])
    expect(statuses[0]!.classes()).toContain('text-green-700'); expect(statuses[1]!.classes()).toContain('text-gray-500')
    const badge = rows[0]!.get('[aria-label="已绑定账号的平台"]')
    expect(badge.text()).toBe('Gemini'); expect(badge.findAll('svg')).toHaveLength(1)
    expect(badge.get('span').classes()).toContain('text-blue-600')
    expect(rows[1]!.find('[aria-label="已绑定账号的平台"]').exists()).toBe(false)
    await rows[1]!.get('select').setValue(9)
    expect(rows[1]!.find('[aria-label="已绑定账号的平台"]').exists()).toBe(false)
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
