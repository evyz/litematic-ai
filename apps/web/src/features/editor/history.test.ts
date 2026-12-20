import { expect, test } from 'vitest'
import type { History, HistoryEdit } from '@/lib/api'
import { warnAboutOthers } from './history'

const edit = (number: number, author: string): HistoryEdit => ({
  number, author, mine: author === 'me', changed: 1, createdAt: '',
  operation: { type: 'fill', from: [0, 0, 0], to: [0, 0, 0], block: 'minecraft:stone' },
})
const history = (current: number, ...edits: HistoryEdit[]): History => ({ current, revision: 1, edits: edits.reverse() })

test('asks only before undoing edits of others', () => {
  const shared = history(4, edit(1, 'anna'), edit(2, 'me'), edit(3, 'boris'), edit(4, 'me'), edit(5, 'anna'))
  expect(warnAboutOthers(shared, 3)).toBeNull()
  expect(warnAboutOthers(shared, 5)).toBeNull() // redo
  expect(warnAboutOthers(shared, 2)).toBe('This undoes 2 edits, 1 of them by boris.')
  expect(warnAboutOthers(shared, 0)).toBe('This undoes 4 edits, 2 of them by boris and anna.')
  expect(warnAboutOthers({ ...shared, current: 3 }, 2)).toBe('This edit was made by boris: Place stone.')
})

test('asks when the undone edits are not loaded', () => {
  const long = history(300, edit(299, 'me'), edit(300, 'me'))
  expect(warnAboutOthers(long, 298)).toBeNull()
  expect(warnAboutOthers(long, 0)).toContain('300 edits')
})
