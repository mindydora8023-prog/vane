/**
 * Pure UI primitives shared across every desktop screen.
 *
 * Deliberately stateless with zero store or API imports so parent pages can
 * enforce the 1Hz tick render budget cleanly.
 */

export * from './primitives/format'
export * from './primitives/feedback'
export * from './primitives/inputs'
export * from './primitives/layout'
