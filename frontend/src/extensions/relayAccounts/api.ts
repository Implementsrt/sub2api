import { apiClient } from '@/api/client'
import { sanitizeUrl } from '@/utils/url'
import { formatWalletBalance } from '../upstreamPricing/wallet'

export type RelayProvider = 'newapi' | 'sub2api' | 'aicoming'
export const aiComingGateway = 'https://api.gptcoming.cn'
const aiComingRechargeURL = 'https://aicoming.top/console.html#billing'
export const walletCurrency = (provider: RelayProvider) => provider === 'aicoming' ? 'CNY' : 'USD'

export interface RelayBinding { account_id: number; name: string; platform: string; remote_key_id: string; pricing_group?: string; pricing_ready?: boolean; pricing_error?: string }
export interface RelayAccount {
  id: number; name: string; provider: RelayProvider; base_url: string; user_id: string
  recharge_url: string; pinned: boolean; sort_order: number; low_balance: string; revision: number
  has_credential: boolean; wallet_balance: string | null; wallet_checked_at: string | null
  has_refresh_token?: boolean; refresh_after?: string | null; refresh_error?: string
  wallet_today_spent?: string | null
  wallet_attempt_at: string | null; wallet_error: string; next_wallet_at: string; bindings: RelayBinding[]
}
export interface RelayForm {
  name: string; provider: RelayProvider; base_url: string; user_id: string; token: string
  refresh_token?: string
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
  async importKey(id: number, key: string, form: { name: string; platform: string; base_url: string; group_ids: number[]; proxy_id: number | null; concurrency?: number; rate_multiplier: number; rate_sync_enabled: boolean; api_key?: string }) {
    return (await apiClient.post<{ account_id: number; existing: boolean }>(`${path(id)}/keys/${encodeURIComponent(key)}/import`, form, { timeout: 60000 })).data
  },
  async bind(id: number, account: number, remoteKey?: string) { await apiClient.post(`${path(id)}/bindings`, { account_id: account, ...(remoteKey ? { remote_key_id: remoteKey } : {}) }) },
  async unbind(id: number, account: number) { await apiClient.delete(`${path(id)}/bindings/${account}`) },
  async refresh(id: number) { return (await apiClient.post<RelayAccount>(`${path(id)}/refresh-wallet`, undefined, { timeout: 45000 })).data },
  async archive(id: number, revision: number) { await apiClient.post(`${path(id)}/archive`, { revision }) },
  async delete(id: number, revision: number) { await apiClient.delete(path(id), { data: { revision } }) },
  async reorder(ids: number[]) { await apiClient.post('/admin/relay-accounts/reorder', { ids }) },
}
export function defaultRechargePath(provider: RelayProvider) {
  if (provider === 'aicoming') return aiComingRechargeURL
  return provider === 'sub2api' ? '/purchase' : '/wallet'
}
export function rechargeURL(relay: Pick<RelayAccount, 'recharge_url' | 'base_url' | 'provider'>) {
  if (relay.recharge_url.trim()) return sanitizeUrl(relay.recharge_url)
  if (relay.provider === 'aicoming') return aiComingRechargeURL
  const base = sanitizeUrl(relay.base_url)
  if (!base) return ''
  const url = new URL(base)
  url.pathname = url.pathname.replace(/\/+$/, '') + defaultRechargePath(relay.provider); url.search = ''; url.hash = ''
  return url.toString()
}
export function walletLow(relay: Pick<RelayAccount, 'wallet_balance' | 'low_balance'>) {
  return relay.wallet_balance !== null && Number.isFinite(Number(relay.wallet_balance)) && Number(relay.wallet_balance) <= Number(relay.low_balance)
}
export function walletLabel(relay: Pick<RelayAccount, 'wallet_balance' | 'provider'>) {
  return formatWalletBalance(relay.wallet_balance, walletCurrency(relay.provider))
}
export function walletHint(relay: RelayAccount) {
  const updated = relay.wallet_checked_at ? new Date(relay.wallet_checked_at).toLocaleString() : '尚未同步'
  const spent = relay.wallet_today_spent == null ? '暂不可用' : formatWalletBalance(relay.wallet_today_spent, walletCurrency(relay.provider))
  return `最后更新时间：${updated}\n今日消耗金额：${spent}`
}
