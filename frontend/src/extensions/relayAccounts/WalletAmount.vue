<template>
  <span class="inline-flex items-center gap-2.5" :class="tone">
    <span class="flex shrink-0 items-center justify-center rounded-xl" :class="large ? 'h-12 w-12' : 'h-8 w-8'">
      <svg class="rounded-xl p-1.5" :class="[large ? 'h-12 w-12' : 'h-8 w-8', low ? 'bg-red-100 dark:bg-red-900/30' : error ? 'bg-amber-100 dark:bg-amber-900/30' : 'bg-primary-100 dark:bg-primary-900/30']" fill="none" viewBox="0 0 24 24" stroke="currentColor" stroke-width="1.5" aria-hidden="true">
        <path stroke-linecap="round" stroke-linejoin="round" d="M2.25 8.25h19.5m-18-4.5h16.5A1.5 1.5 0 0121.75 5.25v13.5a1.5 1.5 0 01-1.5 1.5H3.75a1.5 1.5 0 01-1.5-1.5V5.25a1.5 1.5 0 011.5-1.5zm13.5 8.25h4.5v4.5h-4.5a2.25 2.25 0 010-4.5zm0 2.25h.008v.008h-.008z" />
      </svg>
    </span>
    <span class="flex min-w-0 flex-col">
      <span class="max-w-40 truncate text-[11px] font-medium opacity-75">{{ label || `钱包余额 · ${currency}` }}</span>
      <span class="whitespace-nowrap font-semibold tabular-nums tracking-tight" :class="large ? 'text-3xl' : 'text-sm'">{{ formatWalletBalance(balance, currency) }}</span>
    </span>
  </span>
</template>

<script setup lang="ts">
import { computed } from 'vue'
import { formatWalletBalance } from '../upstreamPricing/wallet'
const props = withDefaults(defineProps<{ balance: string | null; label?: string; currency?: string; low?: boolean; error?: boolean; large?: boolean }>(), { currency: 'USD' })
const tone = computed(() => props.low ? 'text-red-600 dark:text-red-400' : props.error ? 'text-amber-600 dark:text-amber-400' : 'text-primary-700 dark:text-primary-300')
</script>
