import { flushPromises, mount } from '@vue/test-utils'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { reactive } from 'vue'
import RelayWalletBar from './RelayWalletBar.vue'
import { rechargeURL, walletHint, walletLabel, walletLow, type RelayAccount } from './api'
import { notifyRelayDeleted, notifyRelayWalletChanged } from './walletEvents'

const api = vi.hoisted(() => ({ get: vi.fn(), post: vi.fn() }))
vi.mock('@/api/client', () => ({ apiClient: api }))
const route = reactive({ fullPath: '/admin/usage' })
vi.mock('vue-router', () => ({ useRoute: () => route }))
const fixture = (id: number, overrides: Partial<RelayAccount> = {}): RelayAccount => ({
  id, name: `站点 ${id}`, provider: 'newapi', base_url: 'https://example.com', user_id: '1', recharge_url: '',
  pinned: true, sort_order: id, low_balance: '5', revision: 1, has_credential: true,
  wallet_balance: '12', wallet_checked_at: new Date().toISOString(), wallet_attempt_at: null, wallet_error: '',
  next_wallet_at: new Date().toISOString(), bindings: [], ...overrides,
})
beforeEach(() => { vi.useFakeTimers(); api.get.mockReset(); api.post.mockReset() })
afterEach(() => vi.useRealTimers())
describe('relay wallet snapshots', () => {
  it('removes deleted wallets immediately and ignores older in-flight results', async () => {
    api.get.mockResolvedValueOnce({ data: [fixture(1), fixture(2)] })
    const wrapper = mount(RelayWalletBar, { global: { stubs: { RouterLink: true } } }); await flushPromises()
    let resolveLoad!: (value: unknown) => void
    api.get.mockImplementationOnce(() => new Promise(resolve => { resolveLoad = resolve }))
    await vi.advanceTimersByTimeAsync(60000)
    notifyRelayDeleted(1); await flushPromises()
    expect(wrapper.findAll('a')).toHaveLength(1)
    resolveLoad({ data: [fixture(1), fixture(2)] }); await flushPromises()
    notifyRelayWalletChanged(fixture(1, { revision: 2 })); await flushPromises()
    expect(wrapper.findAll('a')).toHaveLength(1)
    expect(wrapper.get('a').text()).toContain('站点 2')
    wrapper.unmount()
  })
  it('shows exactly two tooltip rows using upstream daily spend with two decimals', () => {
    const hint = walletHint(fixture(1, { wallet_today_spent: '1.236' }))
    expect(hint.split('\n')).toHaveLength(2)
    expect(hint.split('\n')[0]).toMatch(/^最后更新时间：/)
    expect(hint.split('\n')[1]).toBe('今日消耗金额：$1.24')
    expect(walletHint(fixture(1))).toContain('今日消耗金额：暂不可用')
    expect(walletHint(fixture(1, { wallet_today_spent: '0' }))).toContain('今日消耗金额：$0.00')
  })
  it('updates pinned wallets immediately and ignores older in-flight snapshots', async () => {
    api.get.mockResolvedValueOnce({ data: [fixture(1), fixture(2)] })
    const wrapper = mount(RelayWalletBar, { global: { stubs: { RouterLink: true } } }); await flushPromises()
    let resolveLoad!: (value: unknown) => void
    api.get.mockImplementationOnce(() => new Promise(resolve => { resolveLoad = resolve }))
    await vi.advanceTimersByTimeAsync(60000)
    notifyRelayWalletChanged(fixture(1, { pinned: false, revision: 2 })); await flushPromises()
    expect(wrapper.findAll('a')).toHaveLength(1)
    resolveLoad({ data: [fixture(1), fixture(2)] }); await flushPromises()
    expect(wrapper.findAll('a')).toHaveLength(1)
    expect(wrapper.get('a').text()).toContain('站点 2')
    notifyRelayWalletChanged(fixture(1, { pinned: true, revision: 3 })); await flushPromises()
    expect(wrapper.findAll('a')).toHaveLength(2)
    wrapper.unmount()
  })
  it('shows pinned wallets in configured order with separate new-tab recharge links', async () => {
    api.get.mockResolvedValue({ data: [fixture(1), fixture(2, { pinned: false }), fixture(3, { sort_order: 0, wallet_balance: '0', recharge_url: 'https://example.org/topup' })] })
    const wrapper = mount(RelayWalletBar, { global: { stubs: { RouterLink: true } } }); await flushPromises()
    const links = wrapper.findAll('a'); expect(links).toHaveLength(2)
    expect(links[0]!.text()).toContain('站点 3'); expect(links[0]!.attributes('href')).toBe('https://example.org/topup')
    expect(links[1]!.attributes('href')).toBe('https://example.com/wallet')
    expect(links[0]!.attributes('target')).toBe('_blank'); expect(links[0]!.attributes('rel')).toContain('noopener')
    expect(links[0]!.classes()).toContain('text-red-600')
    expect(api.get).toHaveBeenCalledTimes(1); expect(api.get.mock.calls[0]![0]).toBe('/admin/relay-accounts')
    wrapper.unmount()
  })
  it('retains amounts on snapshot errors without exposing diagnostics or calling upstream', async () => {
    api.get.mockResolvedValueOnce({ data: [fixture(1, { wallet_balance: '-2.5' })] })
    const wrapper = mount(RelayWalletBar, { global: { stubs: { RouterLink: true } } }); await flushPromises()
    api.get.mockRejectedValue(new Error('synthetic-private-error'))
    await vi.advanceTimersByTimeAsync(60000); await flushPromises()
    expect(wrapper.text()).toContain('$-2.50'); expect(wrapper.text()).toContain('保留上次结果')
    expect(wrapper.text()).not.toContain('synthetic-private-error')
    expect(api.get.mock.calls.every(call => call[0] === '/admin/relay-accounts')).toBe(true)
    wrapper.unmount()
  })
  it('saves wallet drag order with hidden stations intact and suppresses recharge clicks after dragging', async () => {
    api.get.mockResolvedValue({ data: [fixture(1), fixture(2, { pinned: false }), fixture(3)] })
    api.post.mockResolvedValue({})
    const changed = vi.fn(); window.addEventListener('relay-wallet-order-changed', changed)
    const wrapper = mount(RelayWalletBar, { global: { stubs: { RouterLink: true } } }); await flushPromises()
    const links = wrapper.findAll('a')
    await links[1]!.trigger('dragstart'); await links[0]!.trigger('drop'); await flushPromises()
    expect(api.post).toHaveBeenCalledWith('/admin/relay-accounts/reorder', { ids: [3, 2, 1] })
    expect(wrapper.findAll('a').map(a => a.text().includes('站点 3'))).toEqual([true, false])
    expect(changed).toHaveBeenCalledTimes(1)
    const click = new MouseEvent('click', { bubbles: true, cancelable: true })
    wrapper.findAll('a')[0]!.element.dispatchEvent(click)
    expect(click.defaultPrevented).toBe(true)
    window.removeEventListener('relay-wallet-order-changed', changed); wrapper.unmount()
  })
  it('restores the prior wallet order when saving fails', async () => {
    api.get.mockResolvedValue({ data: [fixture(1), fixture(2)] })
    api.post.mockRejectedValue(new Error('synthetic-private-sort-error'))
    const wrapper = mount(RelayWalletBar, { global: { stubs: { RouterLink: true } } }); await flushPromises()
    const links = wrapper.findAll('a')
    await links[1]!.trigger('dragstart'); await links[0]!.trigger('drop'); await flushPromises()
    expect(wrapper.findAll('a')[0]!.text()).toContain('站点 1')
    expect(wrapper.get('[role="alert"]').text()).toContain('顺序保存失败')
    expect(wrapper.text()).not.toContain('synthetic-private-sort-error')
    wrapper.unmount()
  })
  it('distinguishes unknown wallets from zero and blocks unsafe recharge schemes', () => {
    expect(walletLabel(fixture(1, { wallet_balance: null }))).toBe('—')
    expect(walletLabel(fixture(1, { wallet_balance: '0' }))).toBe('$0.00')
    expect(walletLow(fixture(1, { wallet_balance: null }))).toBe(false)
    expect(walletLow(fixture(1, { wallet_balance: '-0.1' }))).toBe(true)
    expect(rechargeURL(fixture(1, { recharge_url: 'javascript:alert(1)' }))).not.toContain('javascript:')
  })
  it('uses provider recharge pages by default and preserves custom URLs and deployment prefixes', () => {
    expect(rechargeURL(fixture(1))).toBe('https://example.com/wallet')
    expect(rechargeURL(fixture(1, { provider: 'sub2api', base_url: 'https://example.com/panel/' }))).toBe('https://example.com/panel/purchase')
    expect(rechargeURL(fixture(1, { base_url: 'https://example.com/panel/' }))).toBe('https://example.com/panel/wallet')
    expect(rechargeURL(fixture(1, { recharge_url: 'https://pay.example.com/recharge?plan=1' }))).toBe('https://pay.example.com/recharge?plan=1')
  })
})
