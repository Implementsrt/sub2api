<template>
  <div class="space-y-5">
    <AccountRelayBinding :account-id="accountId" @loaded="relayId = $event" @changed="bindingChanged" />
    <template v-if="relayId">
      <hr class="border-gray-200 dark:border-dark-600" />
      <p class="text-sm text-gray-500">以下配置仅作用于当前 Key 账号。上游计费分组用于预计扣费；实际 Key 倍率由定时任务独立同步，开关与间隔在“账号设置”和账号列表中调整。</p>
      <UpstreamPricingPanel :key="revision" :account-id="accountId" @changed="emit('changed')" />
    </template>
    <p v-else-if="relayId === 0" class="text-sm text-gray-500">先绑定中转站登录账号，再为此 Key 选择上游分组并配置定价。</p>
  </div>
</template>
<script setup lang="ts">
import { ref } from 'vue'
import AccountRelayBinding from './AccountRelayBinding.vue'
import UpstreamPricingPanel from '@/extensions/upstreamPricing/UpstreamPricingPanel.vue'

defineProps<{ accountId: number }>()
const emit = defineEmits<{ changed: []; 'binding-changed': [relayId: number] }>()
const relayId = ref<number | null>(null)
const revision = ref(0)
function bindingChanged(id: number) { relayId.value = id; revision.value++; emit('binding-changed', id); emit('changed') }
</script>
