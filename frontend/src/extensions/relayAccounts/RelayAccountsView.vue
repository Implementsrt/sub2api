<template>
  <AppLayout>
    <div class="space-y-5">
      <div class="flex flex-wrap items-center justify-between gap-3">
        <div><h1 class="text-2xl font-semibold">中转站账号</h1><p class="mt-1 text-sm text-gray-500">管理中转站登录、Key 和钱包。上游分组与定价自动匹配，具体 Key 的账号设置可独立调整。</p></div>
        <div class="flex gap-2"><button class="btn btn-secondary" :disabled="busy" @click="reload">刷新列表</button><button class="btn btn-primary" :disabled="busy" @click="newRelay">添加中转站账号</button></div>
      </div>
      <p v-if="error" role="alert" class="rounded-lg bg-red-50 p-3 text-sm text-red-700 dark:bg-red-900/20 dark:text-red-300">{{ error }}</p>
      <p v-if="notice" role="status" class="text-sm text-green-700 dark:text-green-400">{{ notice }}</p>
      <router-link v-if="noticeAccount" class="inline-block text-sm text-primary-600 underline" :to="accountSettingsLink(noticeAccount)">查看账号设置 / 倍率</router-link>
      <div class="grid gap-5 xl:grid-cols-[18rem,minmax(0,1fr)]">
        <aside class="space-y-2" aria-label="中转站账号列表">
          <p class="px-1 text-xs text-gray-500">拖动账号卡片调整顺序，同步到顶部余额栏</p>
          <button v-for="relay in relays" :key="relay.id" class="w-full rounded-xl border p-4 text-left transition-colors" :class="[selectedId === relay.id ? 'border-primary-500 bg-primary-50 dark:bg-primary-900/20' : 'border-gray-200 bg-white dark:border-dark-600 dark:bg-dark-800', draggedId === relay.id ? 'opacity-50' : '']" :disabled="busy" :draggable="!busy && !editing" @dragstart="startDrag($event, relay.id)" @dragover.prevent @drop.prevent="dropRelay(relay.id)" @dragend="draggedId = 0" @click="selectRelay(relay)">
            <span class="flex items-center justify-between gap-2"><span class="truncate font-medium">{{ relay.name }}</span><span aria-hidden="true" class="cursor-grab text-gray-400">⠿</span></span>
            <span class="mt-1 block truncate text-xs text-gray-500">{{ relay.base_url }}</span>
            <WalletAmount class="mt-3" :balance="relay.wallet_balance" :low="walletLow(relay)" :error="!!relay.wallet_error" />
            <span class="mt-2 block text-xs text-gray-500">{{ relay.bindings.length }} 个关联 Key 账号 · {{ relay.pinned ? '顶部显示' : '顶部隐藏' }}</span>
            <span v-if="relay.wallet_error" class="mt-1 block text-xs text-amber-600">余额同步异常</span>
          </button>
          <p v-if="!relays.length && !loading" class="p-4 text-sm text-gray-500">暂无中转站账号，请先添加。</p>
        </aside>
        <section class="min-w-0 space-y-5">
          <form v-if="editing" class="card space-y-4 p-5" @submit.prevent="saveRelay">
            <h2 class="font-semibold">{{ selectedId ? '编辑中转站账号' : '添加中转站账号' }}</h2>
            <fieldset :disabled="busy" class="grid gap-4 sm:grid-cols-2">
              <label class="text-sm">名称<input v-model.trim="form.name" class="input mt-1" maxlength="120" required placeholder="例如：A 站 · 主号" /></label>
              <label class="text-sm">站点类型<select v-model="form.provider" class="input mt-1" :disabled="hasBindings"><option value="newapi">New API</option><option value="sub2api">Sub2API</option></select></label>
              <label class="text-sm">Base URL<input v-model.trim="form.base_url" class="input mt-1" type="url" required :disabled="hasBindings" placeholder="https://example.com" /></label>
              <label v-if="form.provider === 'newapi'" class="text-sm">站点用户 ID<input v-model.trim="form.user_id" class="input mt-1" inputmode="numeric" :disabled="hasBindings" /></label>
              <label class="text-sm">面板访问令牌<input v-model="form.token" class="input mt-1" type="password" autocomplete="new-password" :placeholder="current?.has_credential ? '已加密保存；留空保留原凭证' : '用于读取面板的令牌，与模型调用 Key 不同'" :required="!current?.has_credential" /></label>
              <label class="text-sm">充值页面<input v-model.trim="form.recharge_url" class="input mt-1" type="url" placeholder="留空时打开 Base URL" /></label>
              <label class="text-sm">低余额提醒阈值（USD）<input v-model.trim="form.low_balance" class="input mt-1" inputmode="decimal" required /></label>
              <label class="text-sm">顶部显示顺序<input v-model.number="form.sort_order" class="input mt-1" type="number" min="-100000" max="100000" /></label>
              <label class="flex items-center gap-2 text-sm"><input v-model="form.pinned" type="checkbox" />在顶部显示余额</label>
            </fieldset>
            <p class="text-xs text-gray-500">面板凭证加密保存，不会替换绑定账号的模型调用 Key。修改站点或登录身份前，请先解除绑定。</p>
            <div class="flex gap-2"><button class="btn btn-primary" :disabled="busy">保存</button><button v-if="current" type="button" class="btn btn-secondary" :disabled="busy" @click="editing = false">取消</button></div>
          </form>
          <template v-if="current">
            <div class="card overflow-hidden p-5" :class="walletLow(current) ? 'bg-gradient-to-br from-red-50 to-white dark:from-red-900/20 dark:to-dark-800' : 'bg-gradient-to-br from-primary-50 to-white dark:from-primary-900/20 dark:to-dark-800'">
              <div class="flex flex-wrap items-start justify-between gap-4"><div><h2 class="mb-4 font-semibold">{{ current.name }}</h2><WalletAmount :balance="current.wallet_balance" :low="walletLow(current)" :error="!!current.wallet_error" large /><span v-if="walletLow(current)" class="ml-3 rounded-full bg-red-100 px-2 py-1 text-xs text-red-700 dark:bg-red-900/40 dark:text-red-300">余额偏低</span><span v-else-if="current.wallet_error" class="ml-3 text-xs text-amber-600">同步异常 · 保留上次余额</span></div>
                <div class="flex gap-2"><button class="btn btn-secondary" :disabled="busy" @click="editRelay">编辑</button><button class="btn btn-secondary" :disabled="busy" @click="refreshWallet">刷新余额</button><a :href="rechargeURL(current)" target="_blank" rel="noopener noreferrer" class="btn btn-primary">前往充值 ↗</a></div>
              </div>
              <p class="mt-4 text-xs text-gray-500">{{ current.wallet_checked_at ? `更新于 ${date(current.wallet_checked_at)}` : '等待首次同步' }} · 多个 Key 共用此钱包</p>
            </div>
            <nav class="flex flex-wrap gap-2" aria-label="中转站账号详情"><button v-for="item in tabs" :key="item.id" class="btn" :class="tab === item.id ? 'btn-primary' : 'btn-secondary'" :disabled="busy" @click="switchTab(item.id)">{{ item.label }}</button></nav>
            <div v-if="tab === 'keys'" class="card space-y-4 p-5">
              <div class="flex flex-wrap items-center justify-between gap-3"><div><p class="text-sm text-gray-500">全部上游 Key 可直接关联本地调用账号，也可添加为新账号。</p><p class="mt-1 text-xs text-gray-500">Key 与分组保存在本地，每小时更新 · {{ keys.checked_at ? `更新于 ${date(keys.checked_at)}` : '首次获取后自动保存' }}</p></div><button class="btn btn-secondary shrink-0" :disabled="keysLoading || busy" @click="loadKeys(true)">刷新 Key</button></div>
              <p v-if="keysError" role="alert" class="text-sm text-amber-700">{{ keysError }}</p>
              <div class="flex flex-wrap gap-2"><input v-model.trim="accountSearch" class="input max-w-xs" placeholder="搜索已有账号名称" @keyup.enter="loadLocalAccounts" /><button class="btn btn-secondary" :disabled="busy" @click="loadLocalAccounts">搜索本地账号</button></div>
              <div class="overflow-x-auto"><table class="w-full text-left text-sm"><thead><tr class="border-b dark:border-dark-600"><th class="p-2">名称</th><th class="p-2">上游分组</th><th class="p-2">状态</th><th class="min-w-72 p-2">关联本地账号</th><th class="p-2">操作</th></tr></thead>
                <tbody><tr v-for="key in keys.items" :key="key.id" class="border-b align-top dark:border-dark-700">
                  <td class="p-2">{{ key.name || `#${key.id}` }}<span v-if="key.key_hint" class="mt-1 block text-xs text-gray-400">{{ key.key_hint }}</span></td><td class="p-2">{{ key.group || key.group_id || '—' }}</td><td class="p-2">{{ key.status || '—' }}</td>
                  <td class="p-2"><div class="flex gap-2"><select v-model.number="rowBindings[key.id]" class="input min-w-48" :aria-label="`${key.name || key.id} 的本地账号`" :disabled="busy"><option :value="0">选择本地 API Key 账号</option><option v-for="account in localAccountOptions" :key="account.id" :value="account.id">{{ account.name }} · {{ account.platform }}{{ bindingOwner(account.id) ? ` · ${bindingOwner(account.id)}` : '' }}</option></select><button class="btn btn-primary shrink-0" :disabled="busy || !rowBindings[key.id]" @click="bindKeyAccount(key)">绑定</button></div>
                    <div v-for="binding in keyBindings(key)" :key="binding.account_id" class="mt-2 space-y-1 text-xs"><p :class="binding.pricing_error ? 'text-amber-600' : 'text-gray-500'">{{ binding.name }} · {{ binding.pricing_ready ? `已匹配定价：${binding.pricing_group}` : binding.pricing_error || '等待自动匹配分组与定价' }}</p><div class="flex gap-3"><router-link class="text-primary-600 underline" :to="accountSettingsLink(binding.account_id)">账号设置 / 倍率</router-link><button class="text-amber-700 underline" :disabled="busy" @click="unbindAccount(binding.account_id)">解除绑定</button></div></div>
                  </td><td class="p-2"><div class="flex whitespace-nowrap gap-3"><button class="text-primary-600 underline" :disabled="busy" @click="reveal(key)">查看 Key</button><button class="text-primary-600 underline" :disabled="busy" @click="prepareImport(key)">{{ imported(key) ? '已导入 / 再次打开' : '添加为账号' }}</button></div></td>
                </tr></tbody>
              </table></div>
              <p v-if="!keys.items.length" class="text-sm text-gray-500">{{ keysLoading ? '正在读取…' : keysLoaded ? '暂无上游 Key' : 'Key 列表暂不可用，请刷新重试' }}</p>
              <p v-else class="text-xs text-gray-500">{{ keys.items.length }} 个 Key · 绑定后自动识别上游分组并同步倍率，无法匹配时可进入账号设置处理。</p>
              <div v-if="unmatchedBindings.length" class="space-y-2 rounded-lg bg-gray-50 p-3 dark:bg-dark-900/50"><p class="text-xs text-gray-500">以下账号尚未对应到当前 Key 列表，请在上方相应行选择并绑定。</p><div v-for="binding in unmatchedBindings" :key="binding.account_id" class="flex flex-wrap items-center gap-3 text-xs"><span>{{ binding.name }} · {{ binding.platform }}</span><router-link class="text-primary-600 underline" :to="accountSettingsLink(binding.account_id)">账号设置 / 倍率</router-link><button class="text-amber-700 underline" :disabled="busy" @click="unbindAccount(binding.account_id)">解除绑定</button></div></div>
              <div v-if="revealed" class="space-y-2 rounded-lg border border-amber-200 p-3 dark:border-amber-900"><p class="text-sm">{{ revealed.name }} · 60 秒后自动隐藏</p><code class="block break-all text-xs">{{ revealed.value }}</code><div class="flex gap-3"><button class="text-sm text-primary-600 underline" @click="copySecret">复制</button><button class="text-sm underline" @click="clearSecret">隐藏</button></div></div>
              <form v-if="importKey" class="space-y-4 rounded-lg border border-gray-200 p-4 dark:border-dark-600" @submit.prevent="doImport">
                <h3 class="font-medium">将 {{ importKey.name || `#${importKey.id}` }} 添加为本地账号</h3>
                <fieldset :disabled="busy" class="grid gap-3 sm:grid-cols-2">
				  <label class="text-sm sm:col-span-2">完整调用 Key（可补充）<input v-model.trim="importForm.api_key" class="input mt-1" type="password" autocomplete="new-password" maxlength="16384" placeholder="站点只能返回脱敏值或无权读取完整 Key 时，在此粘贴" /><span v-if="importKey.key_hint" class="mt-1 block text-xs text-gray-500">站点返回：{{ importKey.key_hint }}</span><span class="mt-1 block text-xs text-gray-500">留空则尝试从站点读取；填写后与所选上游 Key 关联，完整值仅保存在 sub2api 调用账号中，倍率按该 Key 定时同步。</span></label>
                  <label class="text-sm">账号名称<input v-model.trim="importForm.name" class="input mt-1" required maxlength="120" /></label>
                  <label class="text-sm">调用平台<select v-model="importForm.platform" class="input mt-1"><option value="openai">OpenAI</option><option value="anthropic">Claude</option><option value="gemini">Gemini</option></select></label>
                  <label class="text-sm">API Base URL<input v-model.trim="importForm.base_url" class="input mt-1" type="url" required /></label>
                  <label class="text-sm">并发数<input v-model.number="importForm.concurrency" class="input mt-1" type="number" min="1" max="1000" /></label>
                  <label class="text-sm">账号统计倍率<input v-model.number="importForm.rate_multiplier" class="input mt-1" type="number" min="0" step="any" required /></label>
                  <label class="flex items-center gap-2 text-sm"><input v-model="importForm.rate_sync_enabled" type="checkbox" />定时同步此 Key 的倍率</label>
                  <label class="text-sm sm:col-span-2">加入本地分组<select v-model="importForm.group_ids" class="input mt-1 min-h-24" multiple><option v-for="group in localGroups.filter(g => g.platform === importForm.platform)" :key="group.id" :value="group.id">{{ group.name }}</option></select></label>
                </fieldset>
                <p class="text-xs text-gray-500">默认开启倍率定时同步，按此 Key 的实际分组更新账号统计倍率，失败保留上次值；上方倍率用于首次同步前。同步间隔沿用账号页的全局设置，与钱包的 5 分钟周期分别运行。重复导入保留已有账号配置。</p>
                <div class="flex gap-2"><button class="btn btn-primary" :disabled="busy">导入并绑定</button><button type="button" class="btn btn-secondary" :disabled="busy" @click="cancelImport">取消</button></div>
              </form>
            </div>
            <div v-if="tab === 'sync'" class="card space-y-3 p-5 text-sm">
              <p>余额更新时间：{{ date(current.wallet_checked_at) }}</p><p>最近查询：{{ date(current.wallet_attempt_at) }}</p><p>下次周期检查：{{ date(current.next_wallet_at) }}</p>
              <p v-if="current.wallet_error" class="text-amber-700">{{ current.wallet_error }}</p>
              <p class="text-gray-500">后台每 5 分钟检查一次；上一周期所有绑定账号都没有上游调用时跳过余额查询。首次添加、重新绑定和手动刷新可立即查询。充值后无调用时，可使用“刷新余额”确认到账。</p>
              <p class="text-gray-500">余额同步独立于价格自动同步开关。同步失败保留上次余额和成功时间。</p>
              <button class="btn btn-secondary text-amber-700" :disabled="busy || !!current.bindings.length" @click="archiveRelay">归档中转站账号</button><p class="text-xs text-gray-500">解除全部绑定后可归档；历史定价记录保留。</p>
            </div>
          </template>
        </section>
      </div>
    </div>
  </AppLayout>
</template>

<script setup lang="ts">
import { computed, onBeforeUnmount, onMounted, reactive, ref, watch } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import AppLayout from '@/components/layout/AppLayout.vue'
import WalletAmount from './WalletAmount.vue'
import { accountSettingsLink } from './accountEditor'
import * as accountsAPI from '@/api/admin/accounts'
import * as groupsAPI from '@/api/admin/groups'
import type { AccountListItem, AdminGroup } from '@/types'
import { relayAPI, rechargeURL, walletLow, type RelayAccount, type RelayForm, type RelayKey, type RelayKeyPage } from './api'

const route = useRoute()
const router = useRouter()
const relays = ref<RelayAccount[]>([])
const selectedId = ref(Number(route.query.relay) || 0)
const current = computed(() => relays.value.find(r => r.id === selectedId.value))
const hasBindings = computed(() => !!current.value?.bindings.length)
const tabs = [{ id: 'keys', label: '上游 Key' }, { id: 'sync', label: '同步状态' }]
const tab = ref(tabs.some(t => t.id === route.query.tab) ? String(route.query.tab) : 'keys')
const editing = ref(false)
const busy = ref(false)
const loading = ref(false)
const error = ref('')
const notice = ref('')
const noticeAccount = ref(0)
const draggedId = ref(0)
const blank = (): RelayForm => ({ name: '', provider: 'newapi', base_url: '', user_id: '', token: '', recharge_url: '', pinned: true, sort_order: 0, low_balance: '5', revision: 0 })
const form = reactive<RelayForm>(blank())
const keys = ref<RelayKeyPage>({ items: [], page: 1, total: 0 })
const keysLoading = ref(false)
const keysLoaded = ref(false)
const keysError = ref('')
const importKey = ref<RelayKey | null>(null)
const importForm = reactive({ name: '', platform: 'openai', base_url: '', concurrency: 3, rate_multiplier: 1, rate_sync_enabled: true, api_key: '', group_ids: [] as number[] })
const localGroups = ref<AdminGroup[]>([])
const localAccounts = ref<AccountListItem[]>([])
const accountSearch = ref('')
const rowBindings = reactive<Record<string, number>>({})
const keyBindings = (key: RelayKey) => current.value?.bindings.filter(b => b.remote_key_id === key.id) || []
const unmatchedBindings = computed(() => current.value?.bindings.filter(b => !keys.value.items.some(k => k.id === b.remote_key_id)) || [])
const localAccountOptions = computed(() => {
  const options = localAccounts.value.map(a => ({ id: a.id, name: a.name, platform: a.platform }))
  for (const binding of current.value?.bindings || []) if (!options.some(a => a.id === binding.account_id)) options.push({ id: binding.account_id, name: binding.name, platform: binding.platform })
  return options
})
function resetRowBindings(force = false) { for (const key of keys.value.items) if (force || rowBindings[key.id] === undefined) rowBindings[key.id] = keyBindings(key)[0]?.account_id || 0 }
const revealed = ref<{ name: string; value: string } | null>(null)
let secretTimer: ReturnType<typeof setTimeout> | undefined
let secretGeneration = 0
let alive = true
let keyGeneration = 0
let keyController: AbortController | undefined
const controller = new AbortController()
const date = (value: string | null | undefined) => value ? new Date(value).toLocaleString() : '尚无'
function clearSecret() { secretGeneration++; revealed.value = null; if (secretTimer) clearTimeout(secretTimer) }
function cancelImport() { importForm.api_key = ''; importKey.value = null }
function resetDetails() { keyGeneration++; keyController?.abort(); keysLoading.value = false; keysLoaded.value = false; keys.value = { items: [], page: 1, total: 0 }; keysError.value = ''; for (const key of Object.keys(rowBindings)) delete rowBindings[key]; cancelImport(); clearSecret(); noticeAccount.value = 0 }
async function reload() {
  loading.value = true
  try {
    const value = await relayAPI.list(controller.signal)
    if (!alive) return
    relays.value = value
    if (selectedId.value && !value.some(r => r.id === selectedId.value)) selectedId.value = 0
    if (!selectedId.value && !editing.value && value.length) {
      const forAccount = value.find(r => r.bindings.some(b => b.account_id === Number(route.query.account)))
      selectedId.value = (forAccount || value[0])!.id
    }
    if (!value.length && !editing.value) newRelay()
  } catch (e) { if (alive) error.value = (e as Error).message || '列表读取失败' }
  finally { loading.value = false }
}
async function run(action: () => Promise<void>) {
  if (busy.value) return
  busy.value = true; error.value = ''; notice.value = ''; noticeAccount.value = 0
  try { await action() } catch (e) { if (alive) error.value = (e as Error).message || '操作失败' }
  finally { busy.value = false }
}
function newRelay() { selectedId.value = 0; editing.value = true; Object.assign(form, blank()); resetDetails() }
function selectRelay(value: RelayAccount) { if (selectedId.value === value.id) { editing.value = false; return }; resetDetails(); selectedId.value = value.id; editing.value = false }
function editRelay() { if (current.value) { Object.assign(form, blank(), current.value, { token: '' }); editing.value = true } }
function saveRelay() { return run(async () => { const result = await relayAPI.save(selectedId.value, { ...form }); if (!alive) return; form.token = ''; selectedId.value = result.id; editing.value = false; await reload(); resetDetails(); void loadKeys(); notice.value = '中转站账号已保存' }) }
function switchTab(value: string) { clearSecret(); cancelImport(); tab.value = value }
async function loadKeys(refresh = false) {
  if (!current.value || keysLoading.value) return
  const id = current.value.id; const generation = ++keyGeneration
  keyController?.abort(); keyController = new AbortController(); keysLoading.value = true; keysError.value = ''; clearSecret()
  try {
    const signal = keyController.signal
    const value = await relayAPI.keys(id, 1, signal, refresh)
    const items = [...value.items]
    for (let page = 2; (page - 1) * 50 < value.total; page++) {
      if (generation !== keyGeneration || !alive) return
      const next = await relayAPI.keys(id, page, signal, refresh)
      items.push(...next.items)
      if (next.last_error) value.last_error = next.last_error
    }
    if (alive && generation === keyGeneration) { keys.value = { ...value, items }; keysLoaded.value = true; keysError.value = value.last_error ? `刷新异常，显示已保存的列表：${value.last_error}` : ''; resetRowBindings() }
  }
  catch (e) { if (alive && generation === keyGeneration) keysError.value = (e as Error).message || 'Key 读取失败' }
  finally { if (generation === keyGeneration) keysLoading.value = false }
}
function reveal(key: RelayKey) { return run(async () => {
  const id = selectedId.value; clearSecret()
  const generation = secretGeneration
  const value = await relayAPI.reveal(id, key.id, controller.signal)
  if (!alive || generation !== secretGeneration || selectedId.value !== id || tab.value !== 'keys') return
  revealed.value = { name: key.name, value }; secretTimer = setTimeout(clearSecret, 60000)
}) }
async function copySecret() { if (!revealed.value) return; try { await navigator.clipboard.writeText(revealed.value.value); notice.value = 'Key 已复制' } catch { error.value = '复制失败，请手动复制' } }
const imported = (key: RelayKey) => current.value?.bindings.some(b => b.remote_key_id === key.id)
async function prepareImport(key: RelayKey) {
  clearSecret(); importKey.value = key
  Object.assign(importForm, { name: `${current.value?.name} · ${key.name || key.id}`.slice(0, 120), base_url: current.value?.base_url || '', rate_multiplier: 1, rate_sync_enabled: true, api_key: '', group_ids: [] })
  try { localGroups.value = await groupsAPI.getAll() } catch { error.value = '本地分组读取失败，可稍后重试' }
}
function doImport() { return run(async () => {
  if (!importKey.value) return
  const value = await relayAPI.importKey(selectedId.value, importKey.value.id, { ...importForm })
  if (!alive) return
  cancelImport()
  await reload(); await loadLocalAccounts(); resetRowBindings(true)
  noticeAccount.value = value.account_id
  notice.value = value.existing ? '此 Key 已有关联账号，已保留原配置' : '已添加并绑定账号，后台将自动匹配上游分组与定价，并定时同步此 Key 的倍率'
}) }
async function loadLocalAccounts() { try { const value = await accountsAPI.list(1, 100, { type: 'apikey', search: accountSearch.value, lite: 'true' }, { signal: controller.signal }); if (alive) localAccounts.value = value.items } catch (e) { if (alive) error.value = (e as Error).message || '本地账号读取失败' } }
function bindingOwner(account: number) { return relays.value.find(r => r.bindings.some(b => b.account_id === account))?.name }
function bindKeyAccount(key: RelayKey) { return run(async () => { const account = rowBindings[key.id]; if (!account) return; await relayAPI.bind(selectedId.value, account, key.id); await reload(); resetRowBindings(true); notice.value = '关联已保存，后台将自动匹配上游分组与定价，并定时同步此 Key 的倍率' }) }
function unbindAccount(id: number) { return run(async () => { await relayAPI.unbind(selectedId.value, id); await reload(); resetRowBindings(true) }) }
function startDrag(event: DragEvent, id: number) { draggedId.value = id; if (event.dataTransfer) { event.dataTransfer.effectAllowed = 'move'; event.dataTransfer.setData('text/plain', String(id)) } }
function dropRelay(target: number) {
  const source = draggedId.value; draggedId.value = 0
  if (!source || source === target || editing.value) return
  return run(async () => {
    const ids = relays.value.map(r => r.id); const from = ids.indexOf(source); const to = ids.indexOf(target)
    if (from < 0 || to < 0) return
    ids.splice(from, 1); ids.splice(to, 0, source)
    await relayAPI.reorder(ids); await reload()
    window.dispatchEvent(new Event('relay-wallet-order-changed')); notice.value = '显示顺序已保存'
  })
}
function refreshWallet() { return run(async () => { try { await relayAPI.refresh(selectedId.value); notice.value = '余额已更新' } finally { await reload() } }) }
function archiveRelay() { return run(async () => { if (!current.value) return; await relayAPI.archive(current.value.id, current.value.revision); selectedId.value = 0; resetDetails(); await reload(); notice.value = '中转站账号已归档' }) }
watch(() => importForm.platform, () => { importForm.group_ids = [] })
watch(selectedId, () => { if (selectedId.value) void loadKeys() })
onMounted(async () => {
  // Existing bookmarks to the former station pricing pane now open the actual Key account.
  if (route.query.tab === 'pricing' && Number(route.query.account) > 0) { await router.replace(accountSettingsLink(Number(route.query.account))); return }
  await reload(); if (selectedId.value && !keysLoaded.value) void loadKeys(); void loadLocalAccounts()
})
const timer = setInterval(() => { if (!busy.value && !editing.value && !document.hidden) { void reload(); if (!importKey.value && !revealed.value) void loadKeys() } }, 60000)
onBeforeUnmount(() => { alive = false; controller.abort(); keyController?.abort(); clearInterval(timer); cancelImport(); clearSecret() })
</script>
