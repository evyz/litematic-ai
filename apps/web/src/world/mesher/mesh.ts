import { DIRECTIONS, type CompiledBlock, type Quad } from './compile'

export interface MeshData {
  /** x, y, z in 1/16 of a block and one unused value for alignment. */
  position: Uint16Array<ArrayBuffer>
  /** u, v, texture layer, shade. */
  tex: Uint16Array<ArrayBuffer>
  index: Uint32Array<ArrayBuffer>
}

export interface SectionMesh {
  solid: MeshData | null
  translucent: MeshData | null
}

class Builder {
  private position: number[] = []
  private tex: number[] = []
  private index: number[] = []

  add(quad: Quad, x: number, y: number, z: number) {
    const first = this.position.length / 4
    const { corners, uv, layer, shade } = quad
    for (let i = 0; i < 4; i++) {
      // Gates inside walls go slightly below the block, hence max.
      this.position.push(
        x + corners[i * 3]!, Math.max(0, y + corners[i * 3 + 1]!), z + corners[i * 3 + 2]!, 0)
      this.tex.push(uv[i * 2]!, uv[i * 2 + 1]!, layer, shade)
    }
    this.index.push(first, first + 1, first + 2, first, first + 2, first + 3)
  }

  build(): MeshData | null {
    if (!this.index.length) return null
    return {
      position: new Uint16Array(this.position),
      tex: new Uint16Array(this.tex),
      index: new Uint32Array(this.index),
    }
  }
}

/**
 * Builds the mesh of one 16x16x16 section. Neighbours go in the DIRECTIONS order;
 * a missing one counts as air, so the edge of the loaded area is drawn.
 */
export function meshSection(
  data: Uint16Array,
  neighbours: (Uint16Array | undefined)[],
  blocks: CompiledBlock[],
): SectionMesh {
  const solid = new Builder()
  const translucent = new Builder()

  const blockAt = (x: number, y: number, z: number, direction: number): CompiledBlock | undefined => {
    const [dx, dy, dz] = DIRECTIONS[direction]!.offset
    const nx = x + dx, ny = y + dy, nz = z + dz
    const outside = (nx | ny | nz) & ~15
    const section = outside ? neighbours[direction] : data
    return section && blocks[section[((ny & 15) << 8) | ((nz & 15) << 4) | (nx & 15)]!]
  }

  for (let i = 0; i < data.length; i++) {
    const id = data[i]!
    if (id === 0) continue
    const block = blocks[id]
    if (!block) continue
    const x = i & 15, z = (i >> 4) & 15, y = i >> 8
    const builder = block.translucent ? translucent : solid
    const covered = block.covered && blockAt(x, y, z, 3)?.group === block.group
    for (const quad of covered ? block.covered! : block.quads) {
      if (quad.neighbour >= 0) {
        const other = blockAt(x, y, z, quad.neighbour)
        if (other && (other.opaque || (block.group !== 0 && other.group === block.group))) continue
      }
      builder.add(quad, x * 16, y * 16, z * 16)
    }
  }
  return { solid: solid.build(), translucent: translucent.build() }
}
