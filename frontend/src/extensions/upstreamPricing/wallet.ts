export function formatWalletBalance(value: string | null | undefined): string {
  if (value == null || value.trim() === '' || !Number.isFinite(Number(value))) return '—'
  return `$${Number(value).toLocaleString(undefined, { minimumFractionDigits: 2, maximumFractionDigits: 2 })}`
}
