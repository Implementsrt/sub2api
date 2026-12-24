<template>
  <span
    v-if="amount != null && amount > 0"
    class="whitespace-nowrap text-xs font-medium tabular-nums text-red-600 dark:text-red-400"
    :title="labels.cacheCost"
  >{{ formatCacheExtraCost(amount) }}</span>
</template>

<script setup lang="ts">
import { formatCacheExtraCost, usePersonalUsageLabels } from './index'

defineProps<{ amount?: number | null }>()
const labels = usePersonalUsageLabels()
</script>
