import { computed, inject, provide, type ComputedRef, type InjectionKey } from 'vue'

interface UsageHeaderRefresh {
  refresh: () => void
  loading: ComputedRef<boolean>
}
const usageHeaderRefreshKey: InjectionKey<UsageHeaderRefresh> = Symbol('usage-header-refresh')

export function provideUsageHeaderRefresh(refresh: () => void, loading: () => boolean) {
  provide(usageHeaderRefreshKey, { refresh, loading: computed(loading) })
}

export function useUsageHeaderRefresh() {
  return inject(usageHeaderRefreshKey, null)
}
