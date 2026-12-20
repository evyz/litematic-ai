import * as THREE from 'three'
import type { CameraPose } from '@/lib/saved-cameras'
import { createPersonMarker, disposePersonMarker } from './render/person-marker'
import { SelectionBox, type Box } from './selection'

/** A placed build that somebody is moving now, where it stands. */
export interface Held extends Box {
  group: string
}

/** News about one connection of somebody to the project. Every news has the whole state. */
export type Peer =
  | { id: string; userId: number; name: string; holding?: Held; left?: false } & CameraPose
  | { id: string; left: true }

export interface Person {
  userId: number
  name: string
  color: string
}

interface Connection extends Person {
  id: string
  /** Where the camera is drawn now. It slides to the target, because poses come 10 times a second. */
  pose: CameraPose
  target: CameraPose
  movedAt: number
  seenAt: number
  marker: THREE.Group
  holding: Held | null
  /** Marks the build in the color of the person, so that others do not take it. */
  holdBox: SelectionBox | null
}

// The server repeats the pose of everyone every 10 seconds. Silence means that it has crashed.
const FORGET_AFTER = 30_000
const SMOOTHNESS = 12 // per second, higher is faster
const HIDE_NEAR = 1.5 // blocks, otherwise a marker would cover the whole screen

/** Other people in the project: their cameras on the map and the list for the interface. */
export class People {
  readonly object = new THREE.Group()
  private readonly connections = new Map<string, Connection>()

  constructor(private readonly onChange: (people: Person[]) => void) {}

  update(peers: Peer[], now = performance.now()) {
    let changed = false
    for (const peer of peers) {
      if (peer.left) {
        changed = this.remove(peer.id) || changed
        continue
      }
      const { id, userId, name, position, yaw, pitch } = peer
      const target = { position, yaw, pitch }
      const known = this.connections.get(id)
      if (known) {
        if (!samePose(known.target, target)) known.movedAt = now
        known.target = target
        known.seenAt = now
        this.setHolding(known, peer.holding ?? null)
        continue
      }
      const color = personColor(userId)
      const marker = createPersonMarker(name, color)
      this.object.add(marker)
      const connection: Connection = {
        id, userId, name, color, pose: target, target, movedAt: now, seenAt: now, marker, holding: null, holdBox: null,
      }
      this.connections.set(id, connection)
      this.setHolding(connection, peer.holding ?? null)
      changed = true
    }
    if (changed) this.report()
  }

  /** Called every frame. */
  animate(delta: number, viewer: THREE.Vector3, now = performance.now()) {
    let changed = false
    for (const connection of this.connections.values()) {
      if (now - connection.seenAt > FORGET_AFTER) {
        changed = this.remove(connection.id) || changed
        continue
      }
      connection.pose = approach(connection.pose, connection.target, 1 - Math.exp(-SMOOTHNESS * delta))
      const { marker, pose } = connection
      marker.position.set(...pose.position)
      marker.rotation.set(pose.pitch, pose.yaw, 0, 'YXZ')
      marker.visible = marker.position.distanceTo(viewer) > HIDE_NEAR
    }
    if (changed) this.report()
  }

  /** Somebody may have several tabs: the one that moved last is where they are. */
  poseOf(userId: number): CameraPose | null {
    let latest: Connection | null = null
    for (const connection of this.connections.values()) {
      if (connection.userId === userId && (!latest || connection.movedAt > latest.movedAt)) latest = connection
    }
    return latest?.pose ?? null
  }

  /** Who is moving this build now, if anybody. */
  holderOf(group: string): Person | null {
    for (const { holding, userId, name, color } of this.connections.values()) {
      if (holding?.group === group) return { userId, name, color }
    }
    return null
  }

  private setHolding(connection: Connection, holding: Held | null) {
    connection.holding = holding
    if (holding && !connection.holdBox) {
      connection.holdBox = new SelectionBox(connection.color)
      this.object.add(connection.holdBox.object)
    }
    connection.holdBox?.show(holding)
  }

  clear() {
    for (const id of this.connections.keys()) this.remove(id)
    this.report()
  }

  private remove(id: string) {
    const connection = this.connections.get(id)
    if (!connection) return false
    this.object.remove(connection.marker)
    disposePersonMarker(connection.marker)
    if (connection.holdBox) {
      this.object.remove(connection.holdBox.object)
      connection.holdBox.dispose()
    }
    return this.connections.delete(id)
  }

  private report() {
    const people = new Map<number, Person>()
    for (const { userId, name, color } of this.connections.values()) people.set(userId, { userId, name, color })
    this.onChange([...people.values()].sort((a, b) => a.name.localeCompare(b.name)))
  }
}

/** Everyone sees the same color. The golden angle keeps neighbouring ids far apart. */
export const personColor = (userId: number) => `hsl(${Math.round((userId * 137.508) % 360)}, 70%, 42%)`

export function samePose(a: CameraPose, b: CameraPose) {
  return a.yaw === b.yaw && a.pitch === b.pitch && a.position.every((v, i) => v === b.position[i])
}

/** Moves a part of the way, 0 to 1. Turns by the shorter side. */
export function approach(from: CameraPose, to: CameraPose, part: number): CameraPose {
  const mix = (a: number, b: number) => a + (b - a) * part
  const turn = THREE.MathUtils.euclideanModulo(to.yaw - from.yaw + Math.PI, 2 * Math.PI) - Math.PI
  return {
    position: from.position.map((v, i) => mix(v, to.position[i]!)) as CameraPose['position'],
    yaw: from.yaw + turn * part,
    pitch: mix(from.pitch, to.pitch),
  }
}
