export function formatWalletBalance(value: string | null | undefined, currency = 'USD'): string {
  if (value == null || value.trim() === '' || !Number.isFinite(Number(value))) return '—'
  const cny = currency === 'CNY'
  return `${cny ? '¥' : '$'}${Number(value).toLocaleString(undefined, { minimumFractionDigits: 2, maximumFractionDigits: cny ? 4 : 2 })}`
}
