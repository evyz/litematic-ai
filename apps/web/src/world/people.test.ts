import { Vector3 } from 'three'
import { beforeEach, expect, test, vi } from 'vitest'
import { approach, People, personColor, type Peer, type Person } from './people'

vi.mock('./render/person-marker', async () => {
  const { Group } = await import('three')
  return { createPersonMarker: () => new Group(), disposePersonMarker: () => {} }
})

const peer = (id: string, userId: number, x = 0): Peer =>
  ({ id, userId, name: `user${userId}`, position: [x, 0, 0], yaw: 0, pitch: 0 })
const viewer = new Vector3(100, 0, 0)
let shown: Person[]
let reports: number
let people: People

beforeEach(() => {
  reports = 0
  people = new People((next) => {
    shown = next
    reports++
  })
})

test('two tabs are one person, at the place of the tab that moved last', () => {
  people.update([peer('a', 1, 1), peer('b', 1, 2), peer('c', 2)], 0)
  expect(shown.map((p) => p.name)).toEqual(['user1', 'user2'])
  people.update([peer('a', 1, 5)], 10)
  people.update([peer('b', 1, 2)], 20) // repeated by the server, not moved
  people.animate(100, viewer, 20)
  expect(people.poseOf(1)!.position[0]).toBeCloseTo(5)
  people.update([{ id: 'a', left: true }], 30)
  expect(shown).toHaveLength(2)
  people.update([{ id: 'b', left: true }], 30)
  expect(shown.map((p) => p.name)).toEqual(['user2'])
  expect(people.poseOf(1)).toBeNull()
})

test('moving does not redraw the interface, silence removes a person', () => {
  people.update([peer('a', 1)], 0)
  people.update([peer('a', 1, 3)], 20_000)
  expect(reports).toBe(1)
  people.animate(0.1, viewer, 49_000)
  expect(shown).toHaveLength(1)
  people.animate(0.1, viewer, 51_000)
  expect(shown).toHaveLength(0)
  expect(people.object.children).toHaveLength(0)
})

test('a marker turns by the shorter side', () => {
  const pose = (yaw: number) => ({ position: [0, 0, 0] as [number, number, number], yaw, pitch: 0 })
  expect(approach(pose(3), pose(-3), 0.5).yaw).toBeCloseTo(Math.PI)
  expect(approach(pose(0.2), pose(0.4), 0.5).yaw).toBeCloseTo(0.3)
  expect(approach(pose(0), pose(20 * Math.PI + 1), 1).yaw).toBeCloseTo(1)
})

test('neighbours have different colors', () => {
  expect(new Set([1, 2, 3, 4, 5].map(personColor)).size).toBe(5)
})
