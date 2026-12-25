import { paymentProvider, type TopupInfo } from '@/api/topup'

export interface TopupInputAmounts {
  minimum: number
  presets: number[]
}

/** Presets are configured in recharge units; token-mode requests use quota units. */
export function topupInputAmounts(
  info: TopupInfo,
  method: string,
  status: { quota_display_type?: string; quota_per_unit?: number }
): TopupInputAmounts | null {
  const tokens = status.quota_display_type === 'TOKENS'
  const scale = tokens ? status.quota_per_unit : 1
  if (typeof scale !== 'number' || !Number.isSafeInteger(scale) || scale <= 0)
    return null
  const provider = paymentProvider(method)
  // Waffo endpoints compare their configured minimum directly with the request;
  // EPay/GMPay and Stripe scale that minimum in token display mode.
  const providerMinimum =
    provider === 'stripe'
      ? info.stripe_min_topup
      : provider === 'waffo'
        ? info.waffo_min_topup
        : provider === 'waffo_pancake'
          ? info.waffo_pancake_min_topup
          : info.min_topup
  // A method minimum only raises the floor in the console; the server checks
  // the provider minimum alone, as upstream does.
  const methodMinimum =
    info.pay_methods.find((item) => item.type === method)?.min_topup ?? 0
  const rawMinimum = Math.max(providerMinimum, methodMinimum)
  const minimum = Math.max(
    1,
    rawMinimum *
      (provider === 'waffo' || provider === 'waffo_pancake' ? 1 : scale)
  )
  const presets = info.amount_options.map((value) => value * scale)
  if (
    !Number.isSafeInteger(minimum) ||
    presets.some((value) => !Number.isSafeInteger(value) || value <= 0)
  )
    return null
  return { minimum, presets }
}

export function validTopupAmount(
  value: number,
  amounts: TopupInputAmounts | null
): boolean {
  return (
    amounts !== null && Number.isSafeInteger(value) && value >= amounts.minimum
  )
}
