<template>
  <div v-if="rows.length" class="flex flex-wrap items-center gap-2 text-xs text-gray-500 dark:text-gray-400">
    <span>{{ labels.cachePage }}</span>
    <button
      v-for="({ type, count, label, color }) in counts"
      :key="type"
      type="button"
      :aria-pressed="filter === type"
      :disabled="count === 0"
      class="rounded px-1.5 py-0.5 hover:bg-gray-100 disabled:opacity-60 dark:hover:bg-dark-700"
      :class="[color, filter === type && 'bg-gray-100 font-semibold dark:bg-dark-700']"
      @click="filter = filter === type ? null : type"
    >{{ label }} {{ count }}</button>
  </div>
</template>

<script setup lang="ts">
import { computed } from 'vue'
import { usePersonalUsageLabels, type CacheAlertFields } from './index'
import { cacheAlertKind, type CacheAlertKind } from './cacheUsage'

const props = defineProps<{ rows: CacheAlertFields[] }>()
const filter = defineModel<CacheAlertKind | null>({ required: true })
const labels = usePersonalUsageLabels()
const counts = computed(() => {
  const total = { anomaly: 0, drop: 0 }
  for (const row of props.rows) {
    const kind = cacheAlertKind(row)
    if (kind) total[kind]++
  }
  return [
    {
      type: 'anomaly' as const,
      count: total.anomaly,
      label: labels.value.cacheAnomaly,
      color: 'text-amber-800 dark:text-amber-200'
    },
    {
      type: 'drop' as const,
      count: total.drop,
      label: labels.value.cacheDrop,
      color: 'text-red-800 dark:text-red-200'
    }
  ]
})
</script>
