import { chunkKey, FRAME_SIZE, parseChunkFrame, shouldKeep, type Chunk, type Columns } from './chunks'
import type { CameraChunk } from './socket'

export interface PublishedWorld {
  palette: string[]
  columns: Columns
  chunks: Chunk[]
}

/** u32 length of the JSON | JSON with the palette and columns | chunk frames, see publicationWorld in Go. */
export function parsePublishedWorld(buffer: ArrayBuffer): PublishedWorld {
  const start = 4 + new DataView(buffer).getUint32(0, true)
  const header = JSON.parse(new TextDecoder().decode(new Uint8Array(buffer, 4, start - 4))) as Omit<PublishedWorld, 'chunks'>
  const chunks: Chunk[] = []
  for (let at = start; at < buffer.byteLength; at += FRAME_SIZE) {
    // Every chunk gets its own memory: it is copied to the worker as a whole.
    chunks.push(parseChunkFrame(buffer.slice(at, at + FRAME_SIZE)))
  }
  return { ...header, chunks }
}

/** Gives out chunks around the camera like ChunkSocket, but all of them are already here and never change. */
export class LoadedChunks {
  private readonly shown = new Set<string>()

  constructor(private readonly chunks: Chunk[], private readonly onChunk: (chunk: Chunk) => void) {}

  moveTo(camera: CameraChunk) {
    const distance = ({ pos }: Chunk) => Math.max(Math.abs(pos.cx - camera.cx), Math.abs(pos.cz - camera.cz))
    for (const chunk of this.chunks) {
      if (!shouldKeep(chunk.pos, camera, camera.radius)) this.shown.delete(chunkKey(chunk.pos))
    }
    const next = this.chunks.filter((c) => distance(c) <= camera.radius && !this.shown.has(chunkKey(c.pos)))
    for (const chunk of next.sort((a, b) => distance(a) - distance(b))) {
      this.shown.add(chunkKey(chunk.pos))
      this.onChunk(chunk)
    }
  }

  // Nobody else is here.
  showPose() {}
  showHolding() {}
  close() {}
}
