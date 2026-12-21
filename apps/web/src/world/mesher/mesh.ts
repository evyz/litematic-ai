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
 * Quads that cover a whole side of their blocks, before merging: 6 directions, 16 slices in each and
 * 16x16 cells in a slice. A cell is the merge number of its quad. One for all sections, always left empty.
 */
const grid = new Int32Array(6 * 16 * 256)
const inSlice = new Uint16Array(6 * 16)

/** Two axes of a slice for each flat axis. */
const SLICE_AXES = [[1, 2], [0, 2], [0, 1]] as const

/**
 * Turns equal neighbouring quads of the grid into big rectangles: as wide as possible, then as high as
 * possible. The texture repeats on them.
 */
function addMerged(quads: Map<number, Quad>, builderOf: (merge: number) => Builder) {
  for (let slice = 0; slice < inSlice.length; slice++) {
    let left = inSlice[slice]!
    if (!left) continue
    inSlice[slice] = 0
    const flat = slice >> 5
    const [a, b] = SLICE_AXES[flat]!
    const start = slice * 256
    for (let cell = 0; left > 0; cell++) {
      const merge = grid[start + cell]!
      if (!merge) continue
      const u = cell & 15, v = cell >> 4
      let width = 1
      while (u + width < 16 && grid[start + cell + width] === merge) width++
      let height = 1
      while (v + height < 16 && rowIs(start + cell + height * 16, width, merge)) height++
      for (let row = 0; row < height; row++) {
        const from = start + cell + row * 16
        grid.fill(0, from, from + width)
      }
      left -= width * height

      const corner = [0, 0, 0], size = [1, 1, 1]
      corner[flat] = slice & 15
      corner[a] = u
      corner[b] = v
      size[a] = width
      size[b] = height
      builderOf(merge).add(stretch(quads.get(merge)!, size), corner[0]! * 16, corner[1]! * 16, corner[2]! * 16)
    }
  }
}

function rowIs(from: number, width: number, merge: number): boolean {
  for (let i = from; i < from + width; i++) if (grid[i] !== merge) return false
  return true
}

/** The same quad over several blocks. */
function stretch(quad: Quad, size: number[]): Quad {
  const { corners, uv } = quad
  const flat = quad.direction >> 1
  // The first two corners differ along one axis, the second and the third along the other.
  const along = [0, 1, 2].find((axis) => corners[axis] !== corners[3 + axis])!
  const across = 3 - flat - along
  // A turned texture has u along the other axis.
  const [uAxis, vAxis] = uv[0] !== uv[2] ? [along, across] : [across, along]
  return {
    ...quad,
    corners: corners.map((c, i) => (i % 3 === flat ? c : c * size[i % 3]!)),
    uv: uv.map((t, i) => t * size[i % 2 ? vAxis : uAxis]!),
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
  const merged = new Map<number, Quad>()
  const translucentMerges = new Set<number>()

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
      if (quad.merge) {
        const flat = quad.direction >> 1
        const slice = quad.direction * 16 + (flat === 0 ? x : flat === 1 ? y : z)
        const cell = slice * 256 + (flat === 2 ? y : z) * 16 + (flat === 0 ? y : x)
        // A block may have two such quads on one side: the second one goes as it is.
        if (!grid[cell]) {
          grid[cell] = quad.merge
          inSlice[slice]!++
          merged.set(quad.merge, quad)
          if (block.translucent) translucentMerges.add(quad.merge)
          continue
        }
      }
      builder.add(quad, x * 16, y * 16, z * 16)
    }
  }
  addMerged(merged, (merge) => (translucentMerges.has(merge) ? translucent : solid))
  return { solid: solid.build(), translucent: translucent.build() }
}
