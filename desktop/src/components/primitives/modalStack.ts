/** Shared modal stack tracker so inputs/hotkeys know when a modal owns Escape. */

let modalSeq = 0
const openModalStack: number[] = []

export function pushModal(): number {
  const id = ++modalSeq
  openModalStack.push(id)
  return id
}

export function popModal(id: number): void {
  const idx = openModalStack.lastIndexOf(id)
  if (idx >= 0) openModalStack.splice(idx, 1)
}

export function isTopModal(id: number): boolean {
  return openModalStack[openModalStack.length - 1] === id
}

/** Returns true if any Modal/ConfirmDialog is currently mounted. */
export function hasOpenModal(): boolean {
  return openModalStack.length > 0
}
