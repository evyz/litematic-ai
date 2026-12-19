import * as THREE from 'three'
import { blockIndex, chunkKey, type ChunkPos } from './chunks'
import { compilePalette, DIRECTIONS } from './mesher/compile'
import { meshSection } from './mesher/mesh'
import { createSectionMeshes, type Materials } from './render/geometry'
import { createMaterials } from './render/materials'
import { createTextureArray } from './render/textures'
import { SelectionBox, type Vec3 } from './selection'

/** A build that is not on the map yet. */
export interface BuildPreview {
  size: Vec3
  palette: string[]
  /** x, y, z and a palette index, one block after another. */
  blocks: number[]
}

/** Shows a build under the cursor. It has its own palette and textures, so the map does not change. */
export class Ghost {
  readonly object = new THREE.Group()
  readonly ready: Promise<void>
  private readonly size: Vec3
  private readonly box = new SelectionBox()
  private readonly meshes: THREE.Mesh[] = []
  private materials: Materials | null = null
  private textures: THREE.DataArrayTexture | null = null
  private disposed = false

  constructor({ size, palette, blocks }: BuildPreview) {
    this.size = size
    this.object.visible = false
    this.box.show({ from: [0, 0, 0], to: [size[0] - 1, size[1] - 1, size[2] - 1] })
    this.object.add(this.box.object)

    const sections = new Map<string, { pos: ChunkPos; data: Uint16Array }>()
    for (let i = 0; i < blocks.length; i += 4) {
      const [x, y, z, id] = blocks.slice(i, i + 4) as [number, number, number, number]
      const pos = { cx: x >> 4, cy: y >> 4, cz: z >> 4 }
      const key = chunkKey(pos)
      if (!sections.has(key)) sections.set(key, { pos, data: new Uint16Array(4096) })
      sections.get(key)!.data[blockIndex(x, y, z)] = id
    }
    const compiled = compilePalette(palette)
    for (const { pos, data } of sections.values()) {
      const neighbours = DIRECTIONS.map(({ offset: [dx, dy, dz] }) =>
        sections.get(chunkKey({ cx: pos.cx + dx, cy: pos.cy + dy, cz: pos.cz + dz }))?.data)
      const corner = new THREE.Vector3(pos.cx * 16, pos.cy * 16, pos.cz * 16)
      const meshes = createSectionMeshes(meshSection(data, neighbours, compiled.blocks), corner, null)
      for (const mesh of meshes) mesh.visible = false
      this.meshes.push(...meshes)
    }
    if (this.meshes.length) this.object.add(...this.meshes)
    this.ready = createTextureArray(compiled.textures).then((textures) => {
      if (this.disposed) {
        textures.dispose()
        return
      }
      this.textures = textures
      this.materials = createMaterials(textures)
      for (const mesh of this.meshes) {
        mesh.material = this.materials[mesh.userData.kind as keyof Materials]
        mesh.visible = true
      }
    })
  }

  /** Show only the build, without the placement highlight. */
  showPreview() {
    this.box.show(null)
    this.object.visible = true
  }

  /** The smallest corner of the build when it stands on this cell. */
  cornerAt([x, y, z]: Vec3): Vec3 {
    return [x - (this.size[0] >> 1), y, z - (this.size[2] >> 1)]
  }

  moveTo(cell: Vec3 | null) {
    this.object.visible = cell !== null
    if (cell) this.object.position.set(...this.cornerAt(cell))
  }

  dispose() {
    this.disposed = true
    this.box.dispose()
    for (const mesh of this.meshes) mesh.geometry.dispose()
    this.textures?.dispose()
    this.materials?.solid.dispose()
    this.materials?.translucent.dispose()
  }
}
