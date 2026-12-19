/// <reference lib="webworker" />
import { chunkKey, type ChunkPos } from '../chunks'
import { DIRECTIONS, type CompiledBlock } from './compile'
import { meshSection, type SectionMesh } from './mesh'

export type ToWorker =
  | { type: 'palette'; blocks: CompiledBlock[] }
  | { type: 'load'; pos: ChunkPos; data: Uint16Array<ArrayBuffer> }
  | { type: 'unload'; pos: ChunkPos }

export interface FromWorker {
  pos: ChunkPos
  mesh: SectionMesh
}

let blocks: CompiledBlock[] = []
const sections = new Map<string, { pos: ChunkPos; data: Uint16Array }>()
const dirty = new Set<string>()
let scheduled = false

self.onmessage = ({ data: message }: MessageEvent<ToWorker>) => {
  if (message.type === 'palette') {
    blocks = message.blocks
    return
  }
  const key = chunkKey(message.pos)
  if (message.type === 'load') {
    sections.set(key, message)
    dirty.add(key)
  } else {
    sections.delete(key)
    dirty.delete(key)
  }
  // Faces on the border of a neighbour appear or disappear.
  for (const neighbour of neighbourKeys(message.pos)) {
    if (sections.has(neighbour)) dirty.add(neighbour)
  }
  schedule()
}

function neighbourKeys({ cx, cy, cz }: ChunkPos): string[] {
  return DIRECTIONS.map(({ offset: [dx, dy, dz] }) => chunkKey({ cx: cx + dx, cy: cy + dy, cz: cz + dz }))
}

// Chunks arrive in bursts. Waiting a little lets neighbours come first and saves repeated work.
function schedule() {
  if (scheduled || !dirty.size) return
  scheduled = true
  setTimeout(work, 8)
}

function work() {
  scheduled = false
  const started = performance.now()
  for (const key of dirty) {
    dirty.delete(key)
    const section = sections.get(key)
    if (!section) continue
    const neighbours = neighbourKeys(section.pos).map((k) => sections.get(k)?.data)
    const mesh = meshSection(section.data, neighbours, blocks)
    const buffers = [mesh.solid, mesh.translucent].flatMap((m) =>
      m ? [m.position.buffer, m.tex.buffer, m.index.buffer] : [])
    self.postMessage({ pos: section.pos, mesh } satisfies FromWorker, { transfer: buffers })
    // Let new messages in: some of the queued sections may already be unloaded.
    if (performance.now() - started > 12) break
  }
  schedule()
}
