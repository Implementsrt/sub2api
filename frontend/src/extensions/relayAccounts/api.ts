import { apiClient } from '@/api/client'
import { sanitizeUrl } from '@/utils/url'
import { formatWalletBalance } from '../upstreamPricing/wallet'

export interface RelayBinding { account_id: number; name: string; platform: string; remote_key_id: string; pricing_group?: string; pricing_ready?: boolean; pricing_error?: string }
export interface RelayAccount {
  id: number; name: string; provider: 'newapi' | 'sub2api'; base_url: string; user_id: string
  recharge_url: string; pinned: boolean; sort_order: number; low_balance: string; revision: number
  has_credential: boolean; wallet_balance: string | null; wallet_checked_at: string | null
  wallet_attempt_at: string | null; wallet_error: string; next_wallet_at: string; bindings: RelayBinding[]
}
export interface RelayForm {
  name: string; provider: 'newapi' | 'sub2api'; base_url: string; user_id: string; token: string
  recharge_url: string; pinned: boolean; sort_order: number; low_balance: string; revision: number
}
export interface RelayKey { id: string; name: string; group: string; group_id: string; status: string; key_hint?: string; key_format?: 'missing' | 'masked' | 'full' }
export interface RelayKeyPage { items: RelayKey[]; page: number; total: number; checked_at?: string; last_error?: string }
const path = (id: number) => `/admin/relay-accounts/${id}`
export const relayAPI = {
  async list(signal?: AbortSignal) { return (await apiClient.get<RelayAccount[]>('/admin/relay-accounts', { signal })).data },
  async save(id: number, form: RelayForm) { return (await apiClient.request<RelayAccount>({ method: id ? 'PUT' : 'POST', url: id ? path(id) : '/admin/relay-accounts', data: form })).data },
  async keys(id: number, page: number, signal?: AbortSignal, refresh = false) { return (await apiClient.get<RelayKeyPage>(`${path(id)}/keys`, { params: { page, ...(refresh ? { refresh: 1 } : {}) }, signal, timeout: 25000 })).data },
  async reveal(id: number, key: string, signal?: AbortSignal) { return (await apiClient.post<{ key: string }>(`${path(id)}/keys/${encodeURIComponent(key)}/reveal`, undefined, { signal, timeout: 25000 })).data.key },
  async importKey(id: number, key: string, form: { name: string; platform: string; base_url: string; group_ids: number[]; concurrency: number; rate_multiplier: number; rate_sync_enabled: boolean; api_key?: string }) {
    return (await apiClient.post<{ account_id: number; existing: boolean }>(`${path(id)}/keys/${encodeURIComponent(key)}/import`, form, { timeout: 60000 })).data
  },
  async bind(id: number, account: number, remoteKey?: string) { await apiClient.post(`${path(id)}/bindings`, { account_id: account, ...(remoteKey ? { remote_key_id: remoteKey } : {}) }) },
  async unbind(id: number, account: number) { await apiClient.delete(`${path(id)}/bindings/${account}`) },
  async refresh(id: number) { return (await apiClient.post<RelayAccount>(`${path(id)}/refresh-wallet`, undefined, { timeout: 45000 })).data },
  async archive(id: number, revision: number) { await apiClient.post(`${path(id)}/archive`, { revision }) },
  async reorder(ids: number[]) { await apiClient.post('/admin/relay-accounts/reorder', { ids }) },
}
export function rechargeURL(relay: Pick<RelayAccount, 'recharge_url' | 'base_url'>) { return sanitizeUrl(relay.recharge_url || relay.base_url) }
export function walletLow(relay: Pick<RelayAccount, 'wallet_balance' | 'low_balance'>) {
  return relay.wallet_balance !== null && Number.isFinite(Number(relay.wallet_balance)) && Number(relay.wallet_balance) <= Number(relay.low_balance)
}
export function walletLabel(relay: Pick<RelayAccount, 'wallet_balance'>) {
  return formatWalletBalance(relay.wallet_balance)
}
export function walletHint(relay: RelayAccount) {
  return [relay.name, relay.wallet_checked_at ? `余额更新于 ${new Date(relay.wallet_checked_at).toLocaleString()}` : '尚未同步余额', relay.wallet_error,
    walletLow(relay) ? `余额低于提醒阈值 $${relay.low_balance}` : '', '每 5 分钟检查；上一周期无调用则跳过。点击打开充值页面。'].filter(Boolean).join('\n')
}
