<template>
  <div class="space-y-2 rounded-lg border border-gray-200 p-3 text-xs dark:border-dark-600">
    <p class="font-medium">上游钱包 · 每 5 分钟</p>
    <p>无本地调用则跳过余额查询；绑定中转站后共用钱包快照。</p>
    <p v-if="failed" class="text-amber-600">同步状态暂不可用</p>
    <template v-else-if="state?.configured">
      <p :title="walletDetails(state, false)">上游钱包：{{ formatWalletBalance(state.wallet_balance, state.wallet_currency) }} · 更新：{{ date(state.wallet_checked_at) }}</p>
      <p v-if="state.wallet_error" class="text-amber-600">{{ state.wallet_error }}</p>
    </template>
    <p v-else class="text-gray-500">应用有效面板配置后自动开始；与价格自动同步开关独立。</p>
  </div>
</template>
<script setup lang="ts">
import { useUpstreamActivity, walletDetails } from './activity'
import { formatWalletBalance } from './wallet'
const props = defineProps<{ accountId: number; revision?: number }>()
const { state, failed } = useUpstreamActivity(() => props.accountId, () => props.revision)
const date = (value: string | null) => value ? new Date(value).toLocaleString() : '尚无'
</script>
