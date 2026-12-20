import { useSyncExternalStore } from 'react'

const STORAGE_KEY = 'recentBlocks'
const LIMIT = 16

const listeners = new Set<() => void>()
let recent = load()

function load(): string[] {
  try {
    const saved: unknown = JSON.parse(localStorage.getItem(STORAGE_KEY) ?? '[]')
    return Array.isArray(saved) ? saved.filter((b): b is string => typeof b === 'string').slice(0, LIMIT) : []
  } catch {
    return [] // a broken list is the same as no list
  }
}

/** Puts blocks to the start of the list. The list is kept in this browser. */
export function rememberBlocks(...blocks: string[]) {
  const used = blocks.map((b) => b.trim()).filter((b) => b && b !== '*')
  if (!used.length) return
  recent = [...new Set([...used, ...recent])].slice(0, LIMIT)
  localStorage.setItem(STORAGE_KEY, JSON.stringify(recent))
  listeners.forEach((listener) => listener())
}

function subscribe(listener: () => void) {
  listeners.add(listener)
  return () => {
    listeners.delete(listener)
  }
}

/** Blocks used last, in this tab and others. */
export function useRecentBlocks(): string[] {
  return useSyncExternalStore(subscribe, () => recent)
}

// Another tab has used a block.
window.addEventListener('storage', (e) => {
  if (e.key !== STORAGE_KEY) return
  recent = load()
  listeners.forEach((listener) => listener())
})
