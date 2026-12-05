<template>
  <AppLayout>
    <div class="space-y-5">
      <div class="flex flex-wrap items-center justify-between gap-3">
        <div><h1 class="text-2xl font-semibold">中转站账号</h1><p class="mt-1 text-sm text-gray-500">管理中转站登录、Key 和钱包。具体 Key 添加为 sub2api 账号后，分别配置分组、倍率和定价。</p></div>
        <div class="flex gap-2"><button class="btn btn-secondary" :disabled="busy" @click="reload">刷新列表</button><button class="btn btn-primary" :disabled="busy" @click="newRelay">添加中转站账号</button></div>
      </div>
      <p v-if="error" role="alert" class="rounded-lg bg-red-50 p-3 text-sm text-red-700 dark:bg-red-900/20 dark:text-red-300">{{ error }}</p>
      <p v-if="notice" role="status" class="text-sm text-green-700 dark:text-green-400">{{ notice }}</p>
      <div class="grid gap-5 xl:grid-cols-[18rem,minmax(0,1fr)]">
        <aside class="space-y-2" aria-label="中转站账号列表">
          <button v-for="relay in relays" :key="relay.id" class="w-full rounded-xl border p-4 text-left transition-colors" :class="selectedId === relay.id ? 'border-primary-500 bg-primary-50 dark:bg-primary-900/20' : 'border-gray-200 bg-white dark:border-dark-600 dark:bg-dark-800'" :disabled="busy" @click="selectRelay(relay)">
            <span class="flex items-center justify-between gap-2"><span class="truncate font-medium">{{ relay.name }}</span><span class="shrink-0 tabular-nums" :class="walletLow(relay) ? 'text-red-600 dark:text-red-400' : ''">{{ walletLabel(relay) }}</span></span>
            <span class="mt-1 block truncate text-xs text-gray-500">{{ relay.base_url }}</span>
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
            <div class="card space-y-3 p-5">
              <div class="flex flex-wrap items-center justify-between gap-3"><h2 class="font-semibold">{{ current.name }} <span class="ml-2 tabular-nums" :class="walletLow(current) ? 'text-red-600' : ''">{{ walletLabel(current) }}</span></h2>
                <div class="flex gap-2"><button class="btn btn-secondary" :disabled="busy" @click="editRelay">编辑</button><button class="btn btn-secondary" :disabled="busy" @click="refreshWallet">刷新余额</button><a :href="rechargeURL(current)" target="_blank" rel="noopener noreferrer" class="btn btn-primary">前往充值 ↗</a></div>
              </div>
              <p class="whitespace-pre-line text-xs text-gray-500">{{ walletHint(current) }}</p>
              <p class="text-xs text-gray-500">钱包按站点登录账号同步，多个 Key 共用一次查询；余额和 Key 额度分别管理。</p>
            </div>
            <nav class="flex flex-wrap gap-2" aria-label="中转站账号详情"><button v-for="item in tabs" :key="item.id" class="btn" :class="tab === item.id ? 'btn-primary' : 'btn-secondary'" :disabled="busy" @click="switchTab(item.id)">{{ item.label }}</button></nav>
            <div v-if="tab === 'keys'" class="card space-y-4 p-5">
              <div class="flex items-center justify-between gap-3"><p class="text-sm text-gray-500">读取该登录账号下的 Key，可查看完整 Key 或导入为本地调用账号。</p><button class="btn btn-secondary shrink-0" :disabled="keysLoading || busy" @click="loadKeys">读取 Key</button></div>
              <p v-if="keysError" role="alert" class="text-sm text-amber-700">{{ keysError }}</p>
              <div class="overflow-x-auto"><table class="w-full text-left text-sm"><thead><tr class="border-b dark:border-dark-600"><th class="p-2">名称</th><th class="p-2">分组</th><th class="p-2">状态</th><th class="p-2">操作</th></tr></thead>
                <tbody><tr v-for="key in keys.items" :key="key.id" class="border-b dark:border-dark-700"><td class="p-2">{{ key.name || `#${key.id}` }}</td><td class="p-2">{{ key.group || key.group_id || '—' }}</td><td class="p-2">{{ key.status || '—' }}</td><td class="p-2"><div class="flex gap-3"><button class="text-primary-600 underline" :disabled="busy" @click="reveal(key)">查看 Key</button><button class="text-primary-600 underline" :disabled="busy" @click="prepareImport(key)">{{ imported(key) ? '已导入 / 再次打开' : '添加为账号' }}</button></div></td></tr></tbody>
              </table></div>
              <p v-if="!keys.items.length" class="text-sm text-gray-500">{{ keysLoading ? '正在读取…' : keysLoaded ? '当前页没有 Key' : '点击“读取 Key”获取列表；需要面板账号读取权限' }}</p>
              <div v-if="keys.total > 50" class="flex items-center gap-3 text-sm"><button class="btn btn-secondary" :disabled="keys.page <= 1 || keysLoading" @click="keyPage(-1)">上一页</button><span>{{ keys.page }} / {{ Math.ceil(keys.total / 50) }}</span><button class="btn btn-secondary" :disabled="keys.page * 50 >= keys.total || keysLoading" @click="keyPage(1)">下一页</button></div>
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
            <div v-if="tab === 'bindings'" class="card space-y-4 p-5">
              <p class="text-sm text-gray-500">这里关联的是 sub2api 中使用具体 Key 的调用账号。每个账号独立配置分组、统计倍率和上游定价，中转站仅提供登录凭证与共享钱包。</p>
              <div class="flex flex-wrap gap-2"><input v-model.trim="accountSearch" class="input max-w-xs" placeholder="搜索已有账号名称" @keyup.enter="loadLocalAccounts" /><button class="btn btn-secondary" :disabled="busy" @click="loadLocalAccounts">搜索</button></div>
              <div class="flex gap-2"><select v-model.number="bindingAccount" class="input"><option :value="0">选择已有 API Key 账号</option><option v-for="account in localAccounts" :key="account.id" :value="account.id">{{ account.name }} · {{ account.platform }}{{ bindingOwner(account.id) ? ` · 当前绑定 ${bindingOwner(account.id)}` : '' }}</option></select><button class="btn btn-primary shrink-0" :disabled="busy || !bindingAccount" @click="bindAccount">绑定</button></div>
			  <label class="block text-sm">对应的上游 Key<select v-model="bindingKey" class="input mt-1"><option value="">自动识别（需要站点允许读取完整 Key）</option><option v-for="key in keys.items" :key="key.id" :value="key.id">{{ key.name || `#${key.id}` }} · {{ key.key_hint || key.group || key.id }}</option></select></label><div class="flex items-center gap-3"><button class="btn btn-secondary" :disabled="busy || keysLoading" @click="loadKeys">读取上游 Key 列表</button><p class="text-xs text-gray-500">已有账号已保存完整 Key 时，选择对应的上游 Key 即可确认关联，无需再次填写。</p></div><p v-if="keysError" role="alert" class="text-sm text-amber-700">{{ keysError }}</p><div v-if="keys.total > 50" class="flex gap-3"><button class="btn btn-secondary" :disabled="keys.page <= 1 || keysLoading" @click="keyPage(-1)">上一页</button><span>{{ keys.page }} / {{ Math.ceil(keys.total / 50) }}</span><button class="btn btn-secondary" :disabled="keys.page * 50 >= keys.total || keysLoading" @click="keyPage(1)">下一页</button></div>
              <ul class="divide-y dark:divide-dark-600"><li v-for="binding in current.bindings" :key="binding.account_id" class="flex items-center justify-between gap-3 py-3 text-sm"><span>{{ binding.name }} · {{ binding.platform }}</span><div class="flex gap-3"><router-link class="text-primary-600 underline" :to="accountSettingsLink(binding.account_id)">账号设置 / 倍率</router-link><button class="text-amber-700 underline" :disabled="busy" @click="unbindAccount(binding.account_id)">解除绑定</button></div></li></ul>
              <p v-if="!current.bindings.length" class="text-sm text-gray-500">尚未绑定本地账号。</p>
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
import { accountSettingsLink } from './accountEditor'
import * as accountsAPI from '@/api/admin/accounts'
import * as groupsAPI from '@/api/admin/groups'
import type { AccountListItem, AdminGroup } from '@/types'
import { relayAPI, rechargeURL, walletHint, walletLabel, walletLow, type RelayAccount, type RelayForm, type RelayKey, type RelayKeyPage } from './api'

const route = useRoute()
const router = useRouter()
const relays = ref<RelayAccount[]>([])
const selectedId = ref(Number(route.query.relay) || 0)
const current = computed(() => relays.value.find(r => r.id === selectedId.value))
const hasBindings = computed(() => !!current.value?.bindings.length)
const tabs = [{ id: 'keys', label: '上游 Key' }, { id: 'bindings', label: '关联 Key 账号' }, { id: 'sync', label: '同步状态' }]
const tab = ref(tabs.some(t => t.id === route.query.tab) ? String(route.query.tab) : 'keys')
const editing = ref(false)
const busy = ref(false)
const loading = ref(false)
const error = ref('')
const notice = ref('')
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
const bindingAccount = ref(0)
const bindingKey = ref('')
const revealed = ref<{ name: string; value: string } | null>(null)
let secretTimer: ReturnType<typeof setTimeout> | undefined
let secretGeneration = 0
let alive = true
let keyGeneration = 0
let keyController: AbortController | undefined
const controller = new AbortController()
const date = (value: string | null) => value ? new Date(value).toLocaleString() : '尚无'
function clearSecret() { secretGeneration++; revealed.value = null; if (secretTimer) clearTimeout(secretTimer) }
function cancelImport() { importForm.api_key = ''; importKey.value = null }
function resetDetails() { keyGeneration++; keyController?.abort(); keysLoading.value = false; keysLoaded.value = false; keys.value = { items: [], page: 1, total: 0 }; keysError.value = ''; bindingKey.value = ''; cancelImport(); clearSecret() }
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
  busy.value = true; error.value = ''; notice.value = ''
  try { await action() } catch (e) { if (alive) error.value = (e as Error).message || '操作失败' }
  finally { busy.value = false }
}
function newRelay() { selectedId.value = 0; editing.value = true; Object.assign(form, blank()); resetDetails() }
function selectRelay(value: RelayAccount) { selectedId.value = value.id; editing.value = false; resetDetails() }
function editRelay() { if (current.value) { Object.assign(form, blank(), current.value, { token: '' }); editing.value = true } }
function saveRelay() { return run(async () => { const result = await relayAPI.save(selectedId.value, { ...form }); if (!alive) return; form.token = ''; selectedId.value = result.id; editing.value = false; await reload(); notice.value = '中转站账号已保存' }) }
function switchTab(value: string) { clearSecret(); cancelImport(); tab.value = value; if (value === 'bindings') void loadLocalAccounts() }
async function loadKeys() {
  if (!current.value || keysLoading.value) return
  const id = current.value.id; const generation = ++keyGeneration
  keyController?.abort(); keyController = new AbortController(); keysLoading.value = true; keysError.value = ''; clearSecret()
  try { const value = await relayAPI.keys(id, keys.value.page, keyController.signal); if (alive && generation === keyGeneration) { keys.value = value; keysLoaded.value = true } }
  catch (e) { if (alive && generation === keyGeneration) keysError.value = (e as Error).message || 'Key 读取失败' }
  finally { if (generation === keyGeneration) keysLoading.value = false }
}
function keyPage(change: number) { keys.value.page += change; void loadKeys() }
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
  await router.push(accountSettingsLink(value.account_id))
}) }
async function loadLocalAccounts() { try { const value = await accountsAPI.list(1, 100, { type: 'apikey', search: accountSearch.value, lite: 'true' }, { signal: controller.signal }); if (alive) localAccounts.value = value.items } catch (e) { if (alive) error.value = (e as Error).message || '本地账号读取失败' } }
function bindingOwner(account: number) { return relays.value.find(r => r.bindings.some(b => b.account_id === account))?.name }
function bindAccount() { return run(async () => { if (bindingKey.value) await relayAPI.bind(selectedId.value, bindingAccount.value, bindingKey.value); else await relayAPI.bind(selectedId.value, bindingAccount.value); bindingAccount.value = 0; bindingKey.value = ''; await reload(); notice.value = '关联已保存，已开启 Key 倍率定时同步；点击“账号设置 / 倍率”配置具体 Key 账号' }) }
function unbindAccount(id: number) { return run(async () => { await relayAPI.unbind(selectedId.value, id); await reload() }) }
function refreshWallet() { return run(async () => { try { await relayAPI.refresh(selectedId.value); notice.value = '余额已更新' } finally { await reload() } }) }
function archiveRelay() { return run(async () => { if (!current.value) return; await relayAPI.archive(current.value.id, current.value.revision); selectedId.value = 0; resetDetails(); await reload(); notice.value = '中转站账号已归档' }) }
watch(() => importForm.platform, () => { importForm.group_ids = [] })
onMounted(async () => {
  // Existing bookmarks to the former station pricing pane now open the actual Key account.
  if (route.query.tab === 'pricing' && Number(route.query.account) > 0) { await router.replace(accountSettingsLink(Number(route.query.account))); return }
  await reload(); if (tab.value === 'bindings') void loadLocalAccounts()
})
const timer = setInterval(() => { if (!busy.value && !editing.value && !document.hidden) void reload() }, 60000)
onBeforeUnmount(() => { alive = false; controller.abort(); keyController?.abort(); clearInterval(timer); cancelImport(); clearSecret() })
</script>
