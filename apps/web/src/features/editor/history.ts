import type { EditRequest, History } from '@/lib/api'
import { shortName } from '@/world/blocks/common'

const ACTIONS = { move: 'Move', ungroup: 'Ungroup', remove: 'Remove' }

export function describe({ type, from, to, block = '', rules = [], name }: EditRequest): string {
  if (type === 'place') return `AI: ${name || 'build'}`
  if (type === 'move' || type === 'ungroup' || type === 'remove') return `${ACTIONS[type]} ${name || 'build'}`
  if (type === 'replace') return rules.map((r) => `${shortName(r.from)} → ${shortName(r.to)}`).join(', ')
  const single = from.join() === to.join()
  if (block === 'air') return single ? 'Remove a block' : 'Delete blocks'
  return `${single ? 'Place' : 'Fill with'} ${shortName(block)}`
}

/**
 * A question to ask before going back to an edit, or null if only own edits are undone.
 * A redo brings work back, so it never asks.
 */
export function warnAboutOthers({ current, edits }: History, target: number): string | null {
  const undone = edits.filter((edit) => edit.number > target && edit.number <= current)
  const others = undone.filter((edit) => !edit.mine)
  if (current - target > undone.length) {
    // The history is loaded only in part, so nobody knows whose the older edits are.
    return `This undoes ${current - target} edits, some of them may be made by other people.`
  }
  if (!others.length) return null
  const authors = new Intl.ListFormat('en').format([...new Set(others.map((edit) => edit.author))])
  if (undone.length === 1) return `This edit was made by ${authors}: ${describe(others[0]!.operation)}.`
  return `This undoes ${undone.length} edits, ${others.length} of them by ${authors}.`
}
