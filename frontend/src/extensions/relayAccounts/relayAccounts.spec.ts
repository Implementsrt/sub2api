import { flushPromises, mount } from '@vue/test-utils'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { reactive } from 'vue'
import RelayWalletBar from './RelayWalletBar.vue'
import { rechargeURL, walletLabel, walletLow, type RelayAccount } from './api'

const api = vi.hoisted(() => ({ get: vi.fn() }))
vi.mock('@/api/client', () => ({ apiClient: api }))
const route = reactive({ fullPath: '/admin/usage' })
vi.mock('vue-router', () => ({ useRoute: () => route }))
const fixture = (id: number, overrides: Partial<RelayAccount> = {}): RelayAccount => ({
  id, name: `站点 ${id}`, provider: 'newapi', base_url: 'https://example.com', user_id: '1', recharge_url: '',
  pinned: true, sort_order: id, low_balance: '5', revision: 1, has_credential: true,
  wallet_balance: '12', wallet_checked_at: new Date().toISOString(), wallet_attempt_at: null, wallet_error: '',
  next_wallet_at: new Date().toISOString(), bindings: [], ...overrides,
})
beforeEach(() => { vi.useFakeTimers(); api.get.mockReset() })
afterEach(() => vi.useRealTimers())
describe('relay wallet snapshots', () => {
  it('shows pinned wallets in configured order with separate new-tab recharge links', async () => {
    api.get.mockResolvedValue({ data: [fixture(1), fixture(2, { pinned: false }), fixture(3, { sort_order: 0, wallet_balance: '0', recharge_url: 'https://example.org/topup' })] })
    const wrapper = mount(RelayWalletBar, { global: { stubs: { RouterLink: true } } }); await flushPromises()
    const links = wrapper.findAll('a'); expect(links).toHaveLength(2)
    expect(links[0]!.text()).toContain('站点 3'); expect(links[0]!.attributes('href')).toBe('https://example.org/topup')
    expect(links[1]!.attributes('href')).toBe('https://example.com/')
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
  it('distinguishes unknown wallets from zero and blocks unsafe recharge schemes', () => {
    expect(walletLabel(fixture(1, { wallet_balance: null }))).toBe('—')
    expect(walletLabel(fixture(1, { wallet_balance: '0' }))).toBe('$0.00')
    expect(walletLow(fixture(1, { wallet_balance: null }))).toBe(false)
    expect(walletLow(fixture(1, { wallet_balance: '-0.1' }))).toBe(true)
    expect(rechargeURL(fixture(1, { recharge_url: 'javascript:alert(1)' }))).not.toContain('javascript:')
  })
})
