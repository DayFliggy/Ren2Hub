import { describe, expect, it } from 'vitest'

import {
  addSignedDecimal,
  formatBillingAmount,
  isSignedDecimal,
  rawBillingAmountTitle,
  signedDecimalSign,
} from '../billingFormat'

describe('billingFormat exact decimal helpers', () => {
  it('validates signed decimal strings without accepting scientific notation or junk', () => {
    expect(isSignedDecimal('0')).toBe(true)
    expect(isSignedDecimal('-0.000001')).toBe(true)
    expect(isSignedDecimal('9007199254740993.123456')).toBe(true)
    expect(isSignedDecimal('1e5')).toBe(false)
    expect(isSignedDecimal('+1.2')).toBe(false)
    expect(isSignedDecimal('01.2')).toBe(false)
    expect(isSignedDecimal('1.')).toBe(false)
    expect(isSignedDecimal('')).toBe(false)
  })

  it('adds signed decimals across arbitrary scales without floating-point drift', () => {
    expect(addSignedDecimal('0.1', '0.2')).toBe('0.3')
    expect(addSignedDecimal('9007199254740993.000001', '0.000002')).toBe(
      '9007199254740993.000003'
    )
    expect(addSignedDecimal('12.50', '-12.50')).toBe('0')
    expect(addSignedDecimal('-0.000125', '-0.000375')).toBe('-0.0005')
    expect(addSignedDecimal('1.000000', '-1.250000')).toBe('-0.25')
  })

  it('computes sign without JS Number conversion', () => {
    expect(signedDecimalSign(null)).toBe(0)
    expect(signedDecimalSign('0')).toBe(0)
    expect(signedDecimalSign('-0.000000')).toBe(0)
    expect(signedDecimalSign('0.000000000000000001')).toBe(1)
    expect(signedDecimalSign('-0.000000000000000001')).toBe(-1)
  })

  it('formats large balances and small differences with currency and precision', () => {
    expect(formatBillingAmount('9007199254740993.125', 'USD')).toBe(
      '$9,007,199,254,740,993.125'
    )
    expect(formatBillingAmount('12.5', 'USD')).toBe('$12.50')
    expect(formatBillingAmount('0.000125', 'USD')).toBe('$0.000125')
    expect(formatBillingAmount('0.0000005', 'USD')).toBe('$0.000001')
    expect(formatBillingAmount('-0.0000004', 'USD', { signed: true })).toBe(
      '$0.00'
    )
    expect(formatBillingAmount('1.2345', 'USD', { signed: true })).toBe(
      '+$1.2345'
    )
    expect(formatBillingAmount('-1.2345', 'CNY', { signed: true })).toBe(
      '-¥1.2345'
    )
    expect(formatBillingAmount('100', 'CREDITS')).toBe('100.00 CREDITS')
    expect(formatBillingAmount(null, 'USD')).toBe('—')
  })

  it('builds raw tooltip titles preserving full precision', () => {
    expect(rawBillingAmountTitle('1.23456789', 'usd')).toBe('1.23456789 USD')
    expect(rawBillingAmountTitle('1.23456789', '')).toBe('1.23456789')
    expect(rawBillingAmountTitle(null, 'USD')).toBe('')
  })
})
