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

export const MAX_RADIUS = 8
const FRAME_SIZE = 8206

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

/** The server forgets sent columns by the same rule, see forget in ws.go. */
export function shouldKeep(pos: { cx: number; cz: number }, camera: { cx: number; cz: number }, radius: number) {
  return Math.max(Math.abs(pos.cx - camera.cx), Math.abs(pos.cz - camera.cz)) <= radius + 1
}
