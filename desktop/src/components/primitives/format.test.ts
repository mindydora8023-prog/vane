import { describe, expect, it } from 'vitest'
import {
  delayColour,
  formatBytes,
  formatDelay,
  formatRate,
  formatRelativeTime,
  healthLabel,
  healthVar,
  quotaPercent,
} from './format'
import { hasOpenModal, isTopModal, popModal, pushModal } from './modalStack'

describe('primitives/format helpers', () => {
  it('formats byte sizes and throughput rates', () => {
    expect(formatBytes(0)).toBe('0 B')
    expect(formatBytes(-5)).toBe('0 B')
    expect(formatBytes(512)).toBe('512 B')
    expect(formatBytes(1024)).toBe('1.0 KB')
    expect(formatBytes(1024 * 1024 * 15)).toBe('15.0 MB')
    expect(formatRate(2048)).toBe('2.0 KB/s')
  })

  it('formats delays and selects latency colors', () => {
    expect(formatDelay(0)).toBe('—')
    expect(formatDelay(88)).toBe('88ms')
    expect(delayColour(0)).toBe('var(--text-faint)')
    expect(delayColour(120)).toBe('var(--ok)')
    expect(delayColour(280)).toBe('var(--warn)')
    expect(delayColour(350)).toBe('var(--danger)')
  })

  it('formats relative time and clamps quota percent', () => {
    const now = 1_700_000_000_000
    expect(formatRelativeTime(0, now)).toBe('—')
    expect(formatRelativeTime(now - 5_000, now)).toBe('刚刚')
    expect(formatRelativeTime(now - 120_000, now)).toBe('2 分钟前')
    expect(formatRelativeTime(now - 7_200_000, now)).toBe('2 小时前')
    expect(quotaPercent(0, 0)).toBe(0)
    expect(quotaPercent(25, 100)).toBe(25)
    expect(quotaPercent(150, 100)).toBe(100)
  })

  it('maps health states to CSS vars and labels', () => {
    expect(healthVar('ok')).toBe('var(--ok)')
    expect(healthVar('degraded')).toBe('var(--warn)')
    expect(healthVar('error')).toBe('var(--danger)')
    expect(healthVar('untaken')).toBe('var(--text-faint)')
    expect(healthLabel('ok')).toBe('正常接管')
    expect(healthLabel('untaken')).toBe('未接管')
  })
})

describe('primitives/modalStack', () => {
  it('tracks nested modals in strict LIFO order', () => {
    expect(hasOpenModal()).toBe(false)
    const first = pushModal()
    expect(hasOpenModal()).toBe(true)
    expect(isTopModal(first)).toBe(true)

    const second = pushModal()
    expect(isTopModal(first)).toBe(false)
    expect(isTopModal(second)).toBe(true)

    popModal(second)
    expect(isTopModal(first)).toBe(true)

    popModal(first)
    expect(hasOpenModal()).toBe(false)
  })
})