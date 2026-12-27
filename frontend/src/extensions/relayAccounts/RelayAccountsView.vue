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
          <div v-for="(relay, index) in relays" :key="relay.id" class="relative">
            <button type="button" class="w-full rounded-xl border p-4 text-left transition-colors" :class="selectedId === relay.id ? 'border-primary-500 bg-primary-50 dark:bg-primary-900/20' : 'border-gray-200 bg-white dark:border-dark-600 dark:bg-dark-800'" :aria-current="selectedId === relay.id" :disabled="busy" @click="selectRelay(relay)">
              <span class="flex items-start justify-between gap-2"><span class="min-w-0 truncate font-medium">{{ relay.name }}</span><span class="shrink-0 text-right text-[10px] leading-4 text-gray-400" title="余额最后更新时间"><span class="block">最后更新</span><time :datetime="relay.wallet_checked_at || undefined">{{ date(relay.wallet_checked_at) }}</time></span></span>
              <span class="mt-1 block truncate text-xs text-gray-500">{{ relay.base_url }}</span>
              <WalletAmount class="mt-3" :balance="relay.wallet_balance" :currency="walletCurrency(relay.provider)" :low="walletLow(relay)" :error="!!relay.wallet_error" />
              <span class="mt-2 block pr-32 text-xs text-gray-500">{{ relay.bindings.length }} 个关联 Key 账号</span>
              <span v-if="relay.wallet_error" class="mt-1 block pr-32 text-xs text-amber-600">余额同步异常</span>
            </button>
            <div class="absolute bottom-3 right-3 flex items-center gap-1">
              <button
                type="button"
                class="btn btn-secondary h-8 w-8 !p-0"
                :aria-label="`上移 ${relay.name}`"
                title="上移"
                :disabled="reorderDisabled || index === 0"
                @click="moveRelay(index, -1)"
              ><Icon name="chevronUp" size="sm" aria-hidden="true" /></button>
              <button
                type="button"
                class="btn btn-secondary h-8 w-8 !p-0"
                :aria-label="`下移 ${relay.name}`"
                title="下移"
                :disabled="reorderDisabled || index === relays.length - 1"
                @click="moveRelay(index, 1)"
              ><Icon name="chevronDown" size="sm" aria-hidden="true" /></button>
              <button
                type="button"
                class="btn btn-secondary h-8 !px-2.5 !py-0 text-xs"
                :aria-label="`${relay.pinned ? '隐藏' : '显示'}顶部余额：${relay.name}`"
                :title="relay.pinned ? '从顶部隐藏余额' : '在顶部显示余额'"
                :disabled="busy"
                @click="savePinned(relay, !relay.pinned)"
              >{{ relay.pinned ? '隐藏' : '显示' }}</button>
            </div>
          </div>
          <p v-if="!relays.length && !loading" class="p-4 text-sm text-gray-500">暂无中转站账号，请先添加。</p>
        </aside>
        <section ref="detailsRef" class="min-w-0 space-y-5" :style="detailsMinHeight ? { minHeight: `${detailsMinHeight}px` } : undefined">
          <form v-if="editing" class="card space-y-4 p-5" @submit.prevent="saveRelay">
            <h2 class="font-semibold">{{ selectedId ? '编辑中转站账号' : '添加中转站账号' }}</h2>
            <fieldset :disabled="busy" class="grid gap-4 sm:grid-cols-2">
              <label class="text-sm">名称<input v-model.trim="form.name" class="input mt-1" maxlength="120" required placeholder="例如：A 站 · 主号" /></label>
              <label class="text-sm">站点类型<select v-model="form.provider" class="input mt-1" :disabled="hasBindings" @change="changeProvider"><option value="newapi">New API</option><option value="sub2api">Sub2API</option><option value="aicoming">AIComing</option></select></label>
              <label class="text-sm">Base URL<input v-model.trim="form.base_url" class="input mt-1" type="url" required :disabled="hasBindings" placeholder="https://example.com" /></label>
              <label v-if="form.provider === 'newapi'" class="text-sm">站点用户 ID<input v-model.trim="form.user_id" class="input mt-1" inputmode="numeric" :disabled="hasBindings" /></label>
              <label v-if="form.provider !== 'aicoming'" class="text-sm">面板访问令牌<input v-model="form.token" class="input mt-1" type="password" autocomplete="new-password" :placeholder="current?.has_credential ? '已加密保存；留空保留原凭证' : '用于读取面板的令牌，与模型调用 Key 不同'" :required="!current?.has_credential || current?.provider !== form.provider" /></label>
              <div v-if="form.provider === 'sub2api'" class="space-y-2 text-sm">
                <label class="block">刷新令牌（可选）<input v-model.trim="form.refresh_token" class="input mt-1" type="password" autocomplete="new-password" maxlength="16384" :disabled="removeRefreshToken" :placeholder="current?.has_refresh_token ? '已加密保存' : '同一面板登录会话的 rt_ 令牌'" /></label>
                <label v-if="current?.has_refresh_token" class="flex items-center gap-2"><input v-model="removeRefreshToken" type="checkbox" />停止自动续期</label>
                <p class="text-xs text-gray-500">保存后会尝试续期，并在过期前自动轮换令牌。请为中转站使用单独的登录会话，避免与浏览器共用同一个刷新令牌。</p>
              </div>
              <label class="text-sm">充值页面<input v-model.trim="form.recharge_url" class="input mt-1" type="url" :placeholder="`留空时打开默认充值页 ${defaultRechargePath(form.provider)}`" /></label>
              <label class="text-sm">低余额提醒阈值（{{ walletCurrency(form.provider) }}）<input v-model.trim="form.low_balance" class="input mt-1" inputmode="decimal" required /></label>
              <label class="flex items-center gap-2 text-sm"><input v-model="form.pinned" type="checkbox" @change="current && savePinned(current, form.pinned)" />在顶部显示余额</label>
            </fieldset>
            <p v-if="form.provider === 'aicoming'" class="text-xs text-gray-500">保存后绑定已配置 AIComing 调用 Key 的本地账号。余额使用最早绑定的账号查询，价格和官方折扣读取公开目录。</p>
            <p v-else class="text-xs text-gray-500">面板凭证加密保存，不会替换绑定账号的模型调用 Key。修改站点或登录身份前，请先解除绑定。</p>
            <div class="flex gap-2"><button class="btn btn-primary" :disabled="busy">保存</button><button v-if="current" type="button" class="btn btn-secondary" :disabled="busy" @click="editing = false">取消</button></div>
          </form>
          <template v-if="current">
            <nav class="flex flex-wrap items-center justify-between gap-3" aria-label="中转站账号详情">
              <div class="flex gap-2"><button v-for="item in tabs" :key="item.id" class="btn" :class="tab === item.id ? 'btn-primary' : 'btn-secondary'" :disabled="busy" @click="switchTab(item.id)">{{ item.label }}</button></div>
              <div class="ml-auto flex flex-wrap gap-2"><button class="btn btn-secondary" :disabled="busy" @click="editRelay">编辑</button><button class="btn btn-secondary" :disabled="busy" @click="refreshWallet">{{ walletRefreshing ? '正在刷新余额…' : '刷新余额' }}</button><a :href="rechargeURL(current)" target="_blank" rel="noopener noreferrer" class="btn btn-primary">前往充值 ↗</a><button class="btn btn-danger" :disabled="busy" :title="hasBindings ? '请先解除全部 Key 绑定' : '删除中转站账号'" @click="requestDelete">删除</button></div>
            </nav>
            <div v-if="tab === 'sync' || current.wallet_error || walletRefreshError" class="card space-y-3 p-5 text-sm" aria-label="余额同步结果" aria-live="polite">
              <p class="font-medium">{{ walletStatus }}</p>
              <dl class="flex flex-wrap gap-x-6 gap-y-2 text-gray-500">
                <div><dt>最后成功</dt><dd>{{ date(current.wallet_checked_at) }}</dd></div>
                <div><dt>最近尝试</dt><dd>{{ date(current.wallet_attempt_at) }}</dd></div>
                <div><dt>下次周期检查</dt><dd>{{ date(current.next_wallet_at) }}</dd></div>
              </dl>
              <p v-if="!walletRefreshing && (walletRefreshError || current.wallet_error)" class="break-words text-amber-700 dark:text-amber-400">{{ walletRefreshError || current.wallet_error }}</p>
              <template v-if="tab === 'sync'">
                <p class="text-gray-500">每 5 分钟检查一次。上一周期有上游调用时自动查询余额，也可随时手动刷新。查询失败时保留上次成功的余额。</p>
                <p v-if="current.provider === 'aicoming'" class="text-gray-500">AIComing 余额从调用接口读取，今日消耗暂不可用。</p>
                <p v-else class="text-gray-500">余额查询优先使用代理。未显式配置代理且本机默认代理拒绝连接时，会尝试直连。</p>
              </template>
            </div>
            <div v-if="tab === 'sync' && current.provider === 'sub2api'" class="card space-y-2 p-5 text-sm" aria-live="polite">
              <p class="font-medium">面板凭证续期</p>
              <p class="text-gray-500">{{ current.has_refresh_token ? `下次尝试 ${date(current.refresh_after)}` : '在编辑中转站账号时填写刷新令牌以开启自动续期。' }}</p>
              <p v-if="current.refresh_error" class="break-words text-amber-700 dark:text-amber-400">{{ current.refresh_error }}</p>
            </div>
            <div v-if="tab === 'keys' && current.provider === 'aicoming'" class="card space-y-4 p-5">
              <p class="text-sm text-gray-500">在账号管理创建 AIComing API Key 账号后，可在这里绑定。同一个钱包下的账号可共用一条中转站记录。</p>
              <div class="flex gap-2">
                <select v-model.number="aiComingAccount" class="input" aria-label="选择本地 AIComing API Key 账号"><option :value="0">选择本地 API Key 账号</option><option v-for="account in localAccountOptions.filter(a => !bindingOwner(a.id))" :key="account.id" :value="account.id">{{ accountOptionLabel(account) }}</option></select>
                <button class="btn btn-primary shrink-0" :disabled="busy || !aiComingAccount" @click="bindAIComing">绑定</button>
              </div>
              <div v-for="binding in current.bindings" :key="binding.account_id" class="flex flex-wrap items-center gap-3 text-sm">
                <span>{{ binding.name }}</span>
                <span v-if="binding.pricing_error" class="text-amber-700">{{ binding.pricing_error }}</span>
                <router-link class="text-primary-600 underline" :to="accountSettingsLink(binding.account_id)">上游定价</router-link>
                <button class="text-red-600 underline" :disabled="busy" @click="requestUnbind(binding.account_id)">解除绑定</button>
              </div>
            </div>
            <div v-else-if="tab === 'keys'" class="card space-y-4 p-5">
              <div class="flex flex-wrap items-center justify-between gap-3"><p class="text-sm text-gray-500">全部上游 Key 可直接关联本地调用账号，也可添加为新账号。</p><button class="btn btn-secondary shrink-0" :disabled="keysLoading || busy" @click="loadKeys(true)">刷新 Key</button></div>
              <p v-if="keysError" role="alert" class="text-sm text-amber-700">{{ keysError }}</p>
              <div class="overflow-x-auto"><table class="w-full text-left text-sm"><thead><tr class="border-b dark:border-dark-600"><th class="p-2">名称</th><th class="p-2">上游分组</th><th class="p-2">状态</th><th class="min-w-72 p-2">关联本地账号</th><th class="p-2">操作</th></tr></thead>
                <tbody><tr v-for="key in keys.items" :key="key.id" class="border-b align-top dark:border-dark-700">
                  <td class="p-2">{{ key.name || `#${key.id}` }}<div v-if="keyPlatforms(key).length" class="mt-2 flex flex-wrap gap-1" aria-label="已绑定账号的平台"><span v-for="platform in keyPlatforms(key)" :key="platform" class="inline-flex items-center gap-1 whitespace-nowrap rounded-md px-2 py-1 text-xs font-medium" :class="platformBadgeLightClass(platform)"><PlatformIcon :platform="platform" size="xs" />{{ platformLabel(platform) }}</span></div></td><td class="p-2">{{ key.group || key.group_id || '—' }}</td><td class="p-2"><span class="inline-flex whitespace-nowrap rounded-full px-2 py-0.5 text-xs font-medium" :class="keyEnabled(key) ? 'bg-green-100 text-green-700 dark:bg-green-900/30 dark:text-green-400' : 'bg-gray-100 text-gray-500 dark:bg-dark-700 dark:text-gray-400'">{{ keyEnabled(key) ? '启用' : '禁用' }}</span></td>
                  <td class="p-2"><div class="flex gap-2"><select v-model.number="rowBindings[key.id]" class="input min-w-48" :aria-label="`${key.name || key.id} 的本地账号`" :disabled="busy"><option :value="0">选择本地 API Key 账号</option><option v-for="account in localAccountOptions" :key="account.id" :value="account.id">{{ accountOptionLabel(account) }}</option></select><button class="btn shrink-0" :class="selectedBinding(key) ? 'btn-danger' : 'btn-primary'" :disabled="busy || !rowBindings[key.id]" @click="toggleKeyBinding(key)">{{ selectedBinding(key) ? '解绑' : '绑定' }}</button></div></td>
                  <td class="p-2"><div class="flex max-w-48 flex-wrap items-center gap-x-3 gap-y-2"><button class="whitespace-nowrap text-primary-600 underline" :disabled="busy" @click="reveal(key)">查看 Key</button><button v-if="!keyBindings(key).length" class="whitespace-nowrap text-primary-600 underline" :disabled="busy" @click="prepareImport(key)">添加为账号</button><router-link v-for="binding in keyBindings(key)" :key="binding.account_id" class="whitespace-nowrap text-primary-600 underline" :title="binding.name" :to="accountSettingsLink(binding.account_id)">账号设置 / 倍率</router-link></div></td>
                </tr></tbody>
              </table></div>
              <p v-if="!keys.items.length" class="text-sm text-gray-500">{{ keysLoading ? '正在读取…' : keysLoaded ? '暂无上游 Key' : 'Key 列表暂不可用，请刷新重试' }}</p>
              <p v-else class="text-xs text-gray-500">{{ keys.items.length }} 个 Key · 绑定后自动识别上游分组并同步倍率，无法匹配时可进入账号设置处理。</p>
              <div v-if="unmatchedBindings.length" class="space-y-2 rounded-lg bg-gray-50 p-3 dark:bg-dark-900/50"><p class="text-xs text-gray-500">以下账号尚未对应到当前 Key 列表，请在上方相应行选择并绑定。</p><div v-for="binding in unmatchedBindings" :key="binding.account_id" class="flex flex-wrap items-center gap-3 text-xs"><span>{{ binding.name }} · {{ binding.platform }}</span><router-link class="text-primary-600 underline" :to="accountSettingsLink(binding.account_id)">账号设置 / 倍率</router-link><button class="text-red-600 underline" :disabled="busy" @click="requestUnbind(binding.account_id)">解除绑定</button></div></div>
              <form v-if="importKey" class="space-y-4 rounded-lg border border-gray-200 p-4 dark:border-dark-600" @submit.prevent="doImport">
                <h3 class="font-medium">将 {{ importKey.name || `#${importKey.id}` }} 添加为本地账号</h3>
                <fieldset :disabled="busy" class="grid gap-3 sm:grid-cols-2">
				  <label class="text-sm sm:col-span-2">完整调用 Key（可补充）<input v-model.trim="importForm.api_key" class="input mt-1" type="password" autocomplete="new-password" maxlength="16384" placeholder="站点只能返回脱敏值或无权读取完整 Key 时，在此粘贴" /><span v-if="importKey.key_hint" class="mt-1 block text-xs text-gray-500">站点返回：{{ importKey.key_hint }}</span><span class="mt-1 block text-xs text-gray-500">留空则尝试从站点读取；填写后与所选上游 Key 关联，完整值仅保存在 sub2api 调用账号中，倍率按该 Key 定时同步。</span></label>
                  <label class="text-sm">账号名称<input v-model.trim="importForm.name" class="input mt-1" required maxlength="120" /></label>
                  <label class="text-sm">调用平台<select v-model="importForm.platform" class="input mt-1"><option value="openai">OpenAI</option><option value="anthropic">Claude</option><option value="gemini">Gemini</option></select></label>
                  <label class="text-sm">API Base URL<input v-model.trim="importForm.base_url" class="input mt-1" type="url" required /></label>
                  <label class="text-sm">并发数<input v-model.number="importForm.concurrency" class="input mt-1" type="number" min="1" max="2147483647" placeholder="自动（默认 10）" /></label>
                  <label class="text-sm">账号统计倍率<input v-model.number="importForm.rate_multiplier" class="input mt-1" type="number" min="0" step="any" required /></label>
                  <label class="flex items-center gap-2 text-sm"><input v-model="importForm.rate_sync_enabled" type="checkbox" />定时同步此 Key 的倍率</label>
                  <div class="space-y-1 text-sm sm:col-span-2">
                    <p>代理</p>
                    <ProxySelector v-if="importProxyState === 'ready'" v-model="importForm.proxy_id" :proxies="importProxies" :disabled="busy" />
                    <p v-else-if="importProxyState === 'loading'" role="status" class="text-gray-500">正在读取代理…</p>
                    <div v-else class="flex items-center gap-2">
                      <p role="alert" class="text-red-600">代理列表读取失败</p>
                      <button type="button" class="text-primary-600 underline" @click="loadImportProxies">重试</button>
                    </div>
                  </div>
                  <div class="space-y-1 text-sm sm:col-span-2">
                    <p>加入本地分组</p>
                    <p v-if="importGroupState === 'loading'" role="status" class="text-gray-500">正在读取本地分组…</p>
                    <div v-else-if="importGroupState === 'error'" class="flex items-center gap-2">
                      <p role="alert" class="text-red-600">本地分组读取失败</p>
                      <button type="button" class="text-primary-600 underline" @click="loadImportGroups">重试分组</button>
                    </div>
                    <select v-else-if="importGroups.length" v-model="importForm.group_ids" aria-label="加入本地分组" class="input min-h-24" multiple>
                      <option v-for="group in importGroups" :key="group.id" :value="group.id">{{ group.name }}</option>
                    </select>
                    <p v-else class="text-gray-500">请先为当前平台启用一个允许 API Key 账号的本地分组。</p>
                    <p v-if="importGroups.length && !importForm.group_ids.length" class="text-gray-500">请至少选择一个本地分组。</p>
                  </div>
                </fieldset>
                <p class="text-xs text-gray-500">并发留空时取 10 或上游明确提供的更高值，也可手动填低一些。导入成功后会在后台尝试同步一次模型。</p>
                <p class="text-xs text-gray-500">默认开启倍率定时同步，按此 Key 的实际分组更新账号统计倍率，失败保留上次值；上方倍率用于首次同步前。同步间隔沿用账号页的全局设置，与钱包的 5 分钟周期分别运行。重复导入保留已有账号配置。</p>
                <div class="flex gap-2"><button class="btn btn-primary" :disabled="busy || !canImport">导入并绑定</button><button type="button" class="btn btn-secondary" :disabled="busy" @click="cancelImport">取消</button></div>
              </form>
            </div>
            <div v-if="tab === 'sync'" class="card space-y-3 p-5 text-sm">
              <button class="btn btn-secondary text-amber-700" :disabled="busy || !!current.bindings.length" @click="archiveRelay">归档中转站账号</button><p class="text-xs text-gray-500">解除全部绑定后可归档；历史定价记录保留。</p>
            </div>
          </template>
        </section>
      </div>
    </div>
    <BaseDialog :show="!!revealed" :title="revealed?.name ? `查看 Key · ${revealed.name}` : '查看 Key'" width="normal" close-on-click-outside @close="clearSecret">
      <p class="mb-3 text-sm text-gray-500">60 秒后自动关闭</p>
      <code class="block select-all break-all rounded-xl bg-gray-50 p-4 text-sm dark:bg-dark-900">{{ revealed?.value }}</code>
      <p v-if="secretNotice" role="status" class="mt-3 text-sm text-green-700 dark:text-green-400">{{ secretNotice }}</p>
      <template #footer><button type="button" class="btn btn-secondary" @click="clearSecret">关闭</button><button type="button" class="btn btn-primary" @click="copySecret">复制 Key</button></template>
    </BaseDialog>
    <BaseDialog :show="!!deleteTarget" title="删除中转站账号" width="narrow" close-on-click-outside @close="cancelDelete">
      <p class="text-sm text-gray-600 dark:text-gray-400">确认删除中转站账号“{{ deleteTarget?.name }}”？</p>
      <p class="mt-2 text-sm text-gray-500">本地调用账号和历史使用记录会保留。</p>
      <p v-if="error" role="alert" class="mt-3 text-sm text-red-600">{{ error }}</p>
      <template #footer><button type="button" class="btn btn-secondary" :disabled="busy" @click="cancelDelete">取消</button><button type="button" class="btn btn-danger" :disabled="busy" @click="confirmDelete">{{ busy ? '正在删除…' : '确认删除' }}</button></template>
    </BaseDialog>
    <BaseDialog :show="!!unbindTarget" title="确认解绑" width="narrow" close-on-click-outside @close="cancelUnbind">
      <p class="text-sm text-gray-600 dark:text-gray-400">确认解除本地账号“{{ unbindTarget?.name }}”与此中转站 Key 的绑定？</p>
      <p v-if="error" role="alert" class="mt-3 text-sm text-red-600">{{ error }}</p>
      <template #footer><button type="button" class="btn btn-secondary" :disabled="busy" @click="cancelUnbind">取消</button><button type="button" class="btn btn-danger" :disabled="busy" @click="confirmUnbind">{{ busy ? '正在解绑…' : '确认解绑' }}</button></template>
    </BaseDialog>
  </AppLayout>
</template>

<script setup lang="ts">
import { computed, onBeforeUnmount, onMounted, reactive, ref, watch } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import AppLayout from '@/components/layout/AppLayout.vue'
import BaseDialog from '@/components/common/BaseDialog.vue'
import PlatformIcon from '@/components/common/PlatformIcon.vue'
import ProxySelector from '@/components/common/ProxySelector.vue'
import Icon from '@/components/icons/Icon.vue'
import { latestUsableGroup, latestUsableProxy } from '@/extensions/personalUsage/accountDefaults'
import { platformBadgeLightClass, platformLabel } from '@/utils/platformColors'
import WalletAmount from './WalletAmount.vue'
import { notifyRelayDeleted, notifyRelayWalletChanged } from './walletEvents'
import { accountSettingsLink } from './accountEditor'
import * as accountsAPI from '@/api/admin/accounts'
import * as groupsAPI from '@/api/admin/groups'
import * as proxiesAPI from '@/api/admin/proxies'
import type { AccountListItem, AccountPlatform, AdminGroup, Proxy } from '@/types'
import { relayAPI, rechargeURL, defaultRechargePath, aiComingGateway, walletCurrency, walletLow, type RelayAccount, type RelayForm, type RelayKey, type RelayKeyPage } from './api'

const route = useRoute()
const router = useRouter()
const relays = ref<RelayAccount[]>([])
const selectedId = ref(Number(route.query.relay) || 0)
const current = computed(() => relays.value.find(r => r.id === selectedId.value))
const hasBindings = computed(() => !!current.value?.bindings.length)
const tabs = computed(() => [{ id: 'keys', label: current.value?.provider === 'aicoming' ? '绑定调用账号' : '上游 Key' }, { id: 'sync', label: '同步状态' }])
const aiComingAccount = ref(0)
const tab = ref(tabs.value.some(t => t.id === route.query.tab) ? String(route.query.tab) : 'keys')
const editing = ref(false)
const busy = ref(false)
const walletRefreshing = ref(false)
const walletRefreshError = ref('')
const walletStatus = computed(() => {
  if (walletRefreshing.value) return '正在查询余额'
  if (walletRefreshError.value || current.value?.wallet_error) return '余额同步失败'
  return current.value?.wallet_checked_at ? '余额同步成功' : '等待首次余额同步'
})
const loading = ref(false)
const reorderDisabled = computed(() => busy.value || loading.value || (editing.value && !!selectedId.value))
const error = ref('')
const notice = ref('')
const noticeAccount = ref(0)
const detailsRef = ref<HTMLElement | null>(null)
const detailsMinHeight = ref(0)
const blank = (): RelayForm => ({ name: '', provider: 'newapi', base_url: '', user_id: '', token: '', refresh_token: '', recharge_url: '', pinned: true, sort_order: 0, low_balance: '5', revision: 0 })
const form = reactive<RelayForm>(blank())
const removeRefreshToken = ref(false)
const keys = ref<RelayKeyPage>({ items: [], page: 1, total: 0 })
const keysLoading = ref(false)
const keysLoaded = ref(false)
const keysError = ref('')
const importKey = ref<RelayKey | null>(null)
const importForm = reactive({ name: '', platform: 'openai' as AccountPlatform, base_url: '', concurrency: '' as number | '', rate_multiplier: 1, rate_sync_enabled: true, api_key: '', group_ids: [] as number[], proxy_id: null as number | null })
const importProxies = ref<Proxy[]>([])
const importProxyState = ref<'loading' | 'ready' | 'error'>('loading')
const importGroupState = ref<'loading' | 'ready' | 'error'>('loading')
const localGroups = ref<AdminGroup[]>([])
const importGroups = computed(() => localGroups.value.filter(group =>
  group.platform === importForm.platform && group.status === 'active' && !group.require_oauth_only
))
const canImport = computed(() => importProxyState.value === 'ready' && importGroupState.value === 'ready' && importForm.group_ids.length > 0)
const localAccounts = ref<AccountListItem[]>([])
const keySnapshots = new Map<number, RelayKeyPage>()
const deletedRelays = new Set<number>()
const rowBindings = reactive<Record<string, number>>({})
const keyBindings = (key: RelayKey) => current.value?.bindings.filter(b => b.remote_key_id === key.id) || []
const keyPlatforms = (key: RelayKey) => [...new Set(keyBindings(key).map(b => b.platform).filter(Boolean))]
const keyEnabled = (key: RelayKey) => ['1', 'active'].includes(String(key.status).trim().toLowerCase())
const selectedBinding = (key: RelayKey) => keyBindings(key).find(b => b.account_id === rowBindings[key.id])
const unmatchedBindings = computed(() => current.value?.bindings.filter(b => !keys.value.items.some(k => k.id === b.remote_key_id)) || [])
const localAccountOptions = computed(() => {
  const options = localAccounts.value.map(a => ({ id: a.id, name: a.name, platform: a.platform }))
  for (const binding of current.value?.bindings || []) if (!options.some(a => a.id === binding.account_id)) options.push({ id: binding.account_id, name: binding.name, platform: binding.platform })
  return options
})
function resetRowBindings(force = false) { for (const key of keys.value.items) if (force || rowBindings[key.id] === undefined) rowBindings[key.id] = keyBindings(key)[0]?.account_id || 0 }
const revealed = ref<{ name: string; value: string } | null>(null)
const unbindTarget = ref<{ relayId: number; accountId: number; name: string } | null>(null)
const deleteTarget = ref<RelayAccount | null>(null)
const secretNotice = ref('')
let secretTimer: ReturnType<typeof setTimeout> | undefined
let secretGeneration = 0
let alive = true
let listGeneration = 0
let keyGeneration = 0
let importGeneration = 0
let keyController: AbortController | undefined
const controller = new AbortController()
const date = (value: string | null | undefined) => value ? new Date(value).toLocaleString() : '尚无'
function clearSecret() { secretGeneration++; revealed.value = null; secretNotice.value = ''; if (secretTimer) clearTimeout(secretTimer) }
function cancelImport() { importGeneration++; importForm.api_key = ''; importKey.value = null }
function resetDetails() { keyGeneration++; keyController?.abort(); keysLoading.value = false; keysLoaded.value = false; keys.value = { items: [], page: 1, total: 0 }; keysError.value = ''; for (const key of Object.keys(rowBindings)) delete rowBindings[key]; cancelImport(); clearSecret(); unbindTarget.value = null; deleteTarget.value = null; noticeAccount.value = 0; walletRefreshError.value = '' }
async function reload() {
  const generation = ++listGeneration
  loading.value = true
  try {
    const value = (await relayAPI.list(controller.signal)).filter(relay => !deletedRelays.has(relay.id))
    if (!alive || generation !== listGeneration) return
    const refreshed = value.find(relay => relay.id === selectedId.value)
    if (refreshed && refreshed.wallet_attempt_at !== current.value?.wallet_attempt_at) walletRefreshError.value = ''
    relays.value = value
    if (selectedId.value && !value.some(r => r.id === selectedId.value)) selectedId.value = 0
    if (!selectedId.value && !editing.value && value.length) {
      const forAccount = value.find(r => r.bindings.some(b => b.account_id === Number(route.query.account)))
      selectedId.value = (forAccount || value[0])!.id
    }
    if (!value.length && !editing.value) newRelay()
  } catch (e) { if (alive && generation === listGeneration) error.value = (e as Error).message || '列表读取失败' }
  finally { if (generation === listGeneration) loading.value = false }
}
async function run(action: () => Promise<void>) {
  if (busy.value) return
  busy.value = true; error.value = ''; notice.value = ''; noticeAccount.value = 0
  try { await action() } catch (e) { if (alive) error.value = (e as Error).message || '操作失败' }
  finally { busy.value = false }
}
function newRelay() { selectedId.value = 0; editing.value = true; detailsMinHeight.value = 0; Object.assign(form, blank()); removeRefreshToken.value = false; resetDetails() }
function changeProvider() {
  form.token = ''
  form.refresh_token = ''
  removeRefreshToken.value = false
  form.user_id = ''
  if (form.provider === 'aicoming') form.base_url = aiComingGateway
  else if (form.base_url === aiComingGateway) form.base_url = ''
}
function selectRelay(value: RelayAccount) {
  if (selectedId.value === value.id) { editing.value = false; return }
  // Reserve the outgoing height before replacing rows so bottom scroll does not clamp.
  detailsMinHeight.value = Math.max(detailsMinHeight.value, detailsRef.value?.getBoundingClientRect().height || 0)
  resetDetails(); selectedId.value = value.id; editing.value = false
  const saved = keySnapshots.get(value.id)
  if (saved) { keys.value = saved; keysLoaded.value = true; keysError.value = saved.last_error || ''; resetRowBindings(true) }
}
const localOrderChange = new Event('relay-wallet-order-changed')
function walletOrderChanged(event: Event) {
  if (event !== localOrderChange) void reload()
}
window.addEventListener('relay-wallet-order-changed', walletOrderChanged)
function moveRelay(index: number, direction: -1 | 1) {
  const destination = index + direction
  if (reorderDisabled.value || destination < 0 || destination >= relays.value.length) return
  const ids = relays.value.map(relay => relay.id)
  const [id] = ids.splice(index, 1)
  if (id === undefined) return
  ids.splice(destination, 0, id)
  return run(async () => {
    await relayAPI.reorder(ids)
    window.dispatchEvent(localOrderChange)
    if (alive) await reload()
  })
}
function editRelay() { if (current.value) { Object.assign(form, blank(), current.value, { token: '' }); removeRefreshToken.value = false; editing.value = true } }
function saveRelay() {
  return run(async () => {
    const refreshToken = removeRefreshToken.value ? '' : form.refresh_token || undefined
    const result = await relayAPI.save(selectedId.value, { ...form, refresh_token: refreshToken })
    if (!alive) return
    form.token = ''
    form.refresh_token = ''
    removeRefreshToken.value = false
    selectedId.value = result.id
    editing.value = false
    notifyRelayWalletChanged(result)
    await reload()
    resetDetails()
    void loadKeys()
    notice.value = '中转站账号已保存'
  })
}
function savePinned(relay: RelayAccount, pinned: boolean) {
  if (relay.pinned === pinned) return
  return run(async () => {
    try {
      // Persist only this choice; other form edits still wait for Save.
      const saved = await relayAPI.save(relay.id, { ...relay, token: '', pinned })
      if (!alive) return
      listGeneration++
      loading.value = false
      relays.value = relays.value.map(item => item.id === saved.id ? { ...item, ...saved, bindings: item.bindings } : item)
      if (editing.value && selectedId.value === saved.id) {
        form.pinned = saved.pinned
        form.revision = saved.revision
      }
      notifyRelayWalletChanged(saved)
      notice.value = saved.pinned ? '已在顶部显示余额' : '已从顶部隐藏余额'
    } catch (e) {
      if (editing.value && selectedId.value === relay.id) form.pinned = relay.pinned
      throw e
    }
  })
}
function switchTab(value: string) { clearSecret(); cancelImport(); unbindTarget.value = null; tab.value = value }
async function loadKeys(refresh = false) {
  if (!current.value || current.value.provider === 'aicoming' || keysLoading.value) return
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
    if (alive && generation === keyGeneration) { keys.value = { ...value, items }; keySnapshots.set(id, keys.value); keysLoaded.value = true; keysError.value = value.last_error ? `刷新异常，显示已保存的列表：${value.last_error}` : ''; resetRowBindings() }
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
async function copySecret() { if (!revealed.value) return; try { await navigator.clipboard.writeText(revealed.value.value); secretNotice.value = 'Key 已复制' } catch { secretNotice.value = '复制失败，请手动复制' } }
async function loadImportProxies() {
  const generation = importGeneration
  importProxyState.value = 'loading'
  try {
    const proxies = await proxiesAPI.getAllWithCount()
    if (generation !== importGeneration) return
    importProxies.value = proxies
    importForm.proxy_id = latestUsableProxy(proxies)
    importProxyState.value = 'ready'
  } catch {
    if (generation === importGeneration) importProxyState.value = 'error'
  }
}
async function loadImportGroups() {
  const generation = importGeneration
  importGroupState.value = 'loading'
  localGroups.value = []
  try {
    const groups = await groupsAPI.getAll()
    if (generation !== importGeneration) return
    localGroups.value = groups
    importGroupState.value = 'ready'
  } catch {
    if (generation === importGeneration) importGroupState.value = 'error'
  }
}
function prepareImport(key: RelayKey) {
  importGeneration++
  clearSecret(); importKey.value = key
  Object.assign(importForm, { name: `${current.value?.name} · ${key.name || key.id}`.slice(0, 120), base_url: current.value?.base_url || '', concurrency: '', rate_multiplier: 1, rate_sync_enabled: true, api_key: '', group_ids: [], proxy_id: null })
  void loadImportProxies()
  void loadImportGroups()
}
function doImport() { return run(async () => {
  if (!importKey.value || !canImport.value) return
  const value = await relayAPI.importKey(selectedId.value, importKey.value.id, {
    ...importForm,
    concurrency: importForm.concurrency === '' ? undefined : importForm.concurrency
  })
  if (!alive) return
  cancelImport()
  await reload(); await loadLocalAccounts(); resetRowBindings(true)
  noticeAccount.value = value.account_id
  notice.value = value.existing ? '此 Key 已有关联账号，已保留原配置' : '已添加账号并关联上游 Key，后台会尝试同步模型和上游定价'
}) }
async function loadLocalAccounts() {
  try {
    const options = { signal: controller.signal }; const filters = { type: 'apikey', lite: 'true' }
    const first = await accountsAPI.list(1, 100, filters, options); const items = [...first.items]
    for (let page = 2; page <= first.pages && alive; page++) { const next = await accountsAPI.list(page, 100, filters, options); items.push(...next.items) }
    if (alive) localAccounts.value = items
  } catch (e) { if (alive) error.value = (e as Error).message || '本地账号读取失败' }
}
function bindingOwner(account: number) { return relays.value.find(r => r.bindings.some(b => b.account_id === account)) }
function accountOptionLabel(account: { id: number; name: string; platform: string }) {
  const segments = account.name.split('·').map(segment => segment.trim().toLowerCase())
  const showPlatform = account.platform && !segments.includes(account.platform.toLowerCase())
  const owner = bindingOwner(account.id)
  const otherStation = owner && owner.id !== selectedId.value ? `已绑定 ${owner.name}` : ''
  return [account.name, showPlatform ? account.platform : '', otherStation].filter(Boolean).join(' · ')
}
function bindAIComing() { return run(async () => {
  await relayAPI.bind(selectedId.value, aiComingAccount.value)
  aiComingAccount.value = 0
  await reload()
  notice.value = '已绑定调用账号，后台会同步人民币余额和公开定价'
}) }
function bindKeyAccount(key: RelayKey) { return run(async () => { const account = rowBindings[key.id]; if (!account) return; await relayAPI.bind(selectedId.value, account, key.id); await reload(); resetRowBindings(true); notice.value = '关联已保存，后台将自动匹配上游分组与定价，并定时同步此 Key 的倍率' }) }
function toggleKeyBinding(key: RelayKey) { const binding = selectedBinding(key); return binding ? requestUnbind(binding.account_id) : bindKeyAccount(key) }
function requestUnbind(accountId: number) {
  const binding = current.value?.bindings.find(b => b.account_id === accountId)
  if (!binding || busy.value) return
  clearSecret(); error.value = ''; unbindTarget.value = { relayId: selectedId.value, accountId, name: binding.name }
}
function cancelUnbind() { if (!busy.value) unbindTarget.value = null }
function confirmUnbind() {
  const target = unbindTarget.value
  if (!target || target.relayId !== selectedId.value) return
  return run(async () => { await relayAPI.unbind(target.relayId, target.accountId); if (!alive) return; unbindTarget.value = null; await reload(); resetRowBindings(true); notice.value = '已解除绑定' })
}
function refreshWallet() {
  return run(async () => {
    const id = selectedId.value
    switchTab('sync')
    walletRefreshError.value = ''
    walletRefreshing.value = true
    try {
      const result = await relayAPI.refresh(id)
      if (alive) {
        relays.value = relays.value.map(relay => relay.id === id ? { ...result, bindings: relay.bindings } : relay)
        notifyRelayWalletChanged(result)
        await reload()
      }
    } catch (e) {
      await reload()
      if (alive && selectedId.value === id) walletRefreshError.value = (e as Error).message || '余额刷新失败，请重试'
    } finally {
      walletRefreshing.value = false
    }
  })
}
function requestDelete() {
  const relay = current.value
  if (!relay || busy.value) return
  clearSecret(); error.value = ''; notice.value = ''
  if (relay.bindings.length) {
    switchTab('keys')
    error.value = `此中转站账号已绑定 ${relay.bindings.length} 个 Key 账号，请先解除全部绑定后再删除`
    return
  }
  deleteTarget.value = relay
}
function cancelDelete() { if (!busy.value) deleteTarget.value = null }
function confirmDelete() {
  const target = deleteTarget.value
  if (!target || target.id !== selectedId.value) return
  return run(async () => {
    await relayAPI.delete(target.id, target.revision)
    if (!alive) return
    deletedRelays.add(target.id); notifyRelayDeleted(target.id); keySnapshots.delete(target.id)
    relays.value = relays.value.filter(relay => relay.id !== target.id)
    selectedId.value = 0; editing.value = false; resetDetails()
    await reload(); notice.value = '中转站账号已删除'
  })
}
function archiveRelay() { return run(async () => { if (!current.value) return; const relay = current.value; await relayAPI.archive(relay.id, relay.revision); notifyRelayWalletChanged({ ...relay, pinned: false }); selectedId.value = 0; resetDetails(); await reload(); notice.value = '中转站账号已归档' }) }
watch(importGroups, groups => {
  const groupID = latestUsableGroup(groups, importForm.platform, 'apikey', false, true)
  importForm.group_ids = groupID == null ? [] : [groupID]
}, { flush: 'sync' })
watch(selectedId, () => { aiComingAccount.value = 0; if (selectedId.value) void loadKeys() })
watch(() => [route.query.relay, route.query.tab], ([id, targetTab]) => {
  if (targetTab !== 'sync') return
  const relay = relays.value.find(item => item.id === Number(id))
  if (relay) selectRelay(relay)
  switchTab('sync')
})
onMounted(async () => {
  // Existing bookmarks to the former station pricing pane now open the actual Key account.
  if (route.query.tab === 'pricing' && Number(route.query.account) > 0) { await router.replace(accountSettingsLink(Number(route.query.account))); return }
  await reload(); if (selectedId.value && !keysLoaded.value) void loadKeys(); void loadLocalAccounts()
})
const timer = setInterval(() => { if (!busy.value && !editing.value && !unbindTarget.value && !deleteTarget.value && !document.hidden) { void reload(); if (!importKey.value && !revealed.value) void loadKeys() } }, 60000)
onBeforeUnmount(() => { alive = false; controller.abort(); keyController?.abort(); clearInterval(timer); cancelImport(); clearSecret(); window.removeEventListener('relay-wallet-order-changed', walletOrderChanged) })
</script>
