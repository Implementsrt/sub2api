<template>
  <div v-if="rows.length" class="flex flex-wrap items-center gap-2 text-xs text-gray-500 dark:text-gray-400">
    <span>{{ labels.cachePage }}</span>
    <button
      v-for="({ type, count, label }) in counts"
      :key="type"
      type="button"
      :aria-pressed="filter === type"
      :disabled="count === 0"
      class="rounded px-2 py-0.5 font-medium enabled:hover:ring-1"
      :class="[cacheAlertColors[type], filter === type && 'ring-1']"
      @click="filter = filter === type ? null : type"
    >{{ label }} {{ count }}</button>
  </div>
</template>

<script setup lang="ts">
import { computed } from 'vue'
import { usePersonalUsageLabels, type CacheAlertFields } from './index'
import { cacheAlertColors, cacheAlertKind, type CacheAlertKind } from './cacheUsage'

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
      label: labels.value.cacheAnomaly
    },
    {
      type: 'drop' as const,
      count: total.drop,
      label: labels.value.cacheDrop
    }
  ]
})
</script>
