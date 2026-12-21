import type { CameraPose } from '@/lib/saved-cameras'

export interface ChunkPos {
  cx: number
  cy: number
  cz: number
}

export interface Chunk {
  pos: ChunkPos
  /** Palette indices, y-z-x order. */
  data: Uint16Array<ArrayBuffer>
}

/** Non-empty chunk columns and the range of their sections. */
export type Columns = { cx: number; cz: number; minCy: number; maxCy: number }[]

export const MAX_RADIUS = 8
export const FRAME_SIZE = 8206

export function chunkKey({ cx, cy, cz }: ChunkPos): string {
  return `${cx},${cy},${cz}`
}

export function blockIndex(x: number, y: number, z: number): number {
  return ((y & 15) << 8) | ((z & 15) << 4) | (x & 15)
}

/** u8 type=1 | u8 version=1 | i32 cx | i32 cy | i32 cz | 4096 x u16, little-endian. */
export function parseChunkFrame(buffer: ArrayBuffer): Chunk {
  const view = new DataView(buffer)
  if (buffer.byteLength !== FRAME_SIZE || view.getUint8(0) !== 1 || view.getUint8(1) !== 1) {
    throw new Error('Unexpected chunk frame')
  }
  return {
    pos: { cx: view.getInt32(2, true), cy: view.getInt32(6, true), cz: view.getInt32(10, true) },
    // Every platform with WebGL is little-endian, so no byte swapping is needed.
    data: new Uint16Array(buffer, 14, 4096),
  }
}

/**
 * Where the fog starts and where it hides everything, in blocks from the camera, or null without fog.
 * The nearest edge of the loaded area is radius chunks away, when the camera is about to leave its chunk.
 */
export function fogRange({ fog, radius }: { fog: boolean; radius: number }): [number, number] | null {
  // Only the chunk of the camera is loaded: its edge may be right here.
  if (!fog || radius === 0) return null
  return [radius * 16 * 0.6, radius * 16]
}

/** A place at the corner of the build from where all of it is in view, or as much as the render distance shows. */
export function overview(columns: Columns, radius: number): CameraPose | null {
  if (!columns.length) return null
  const range = (from: number[], to: number[]) => [Math.min(...from) * 16, (Math.max(...to) + 1) * 16] as const
  const [x0, x1] = range(columns.map((c) => c.cx), columns.map((c) => c.cx))
  const [y0, y1] = range(columns.map((c) => c.minCy), columns.map((c) => c.maxCy))
  const [z0, z1] = range(columns.map((c) => c.cz), columns.map((c) => c.cz))
  const size = Math.hypot(x1 - x0, y1 - y0, z1 - z0)
  const away = Math.min(size * 0.75, Math.max(radius, 1) * 16 * 0.6)
  const x = (x0 + x1) / 2 + away * Math.SQRT1_2
  const z = (z0 + z1) / 2 + away * Math.SQRT1_2
  // A big build is seen from above, because the camera is over it.
  const inside = x < x1 && z < z1
  const middle = (y0 + y1) / 2
  const y = inside ? y1 + 16 : middle + away * 0.6
  return { position: [x, y, z], yaw: Math.PI / 4, pitch: -Math.atan2(y - middle, away) }
}

/** The server forgets sent columns by the same rule, see forget in ws.go. */
export function shouldKeep(pos: { cx: number; cz: number }, camera: { cx: number; cz: number }, radius: number) {
  return Math.max(Math.abs(pos.cx - camera.cx), Math.abs(pos.cz - camera.cz)) <= radius + 1
}
