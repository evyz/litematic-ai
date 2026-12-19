import * as THREE from 'three'
import type { MeshData, SectionMesh } from '../mesher/mesh'
import type { createMaterials } from './materials'

export type Materials = ReturnType<typeof createMaterials>
export type LayerKind = keyof Materials

/** One mesh per layer of a section. Materials may come later, see userData.kind. */
export function createSectionMeshes(mesh: SectionMesh, position: THREE.Vector3Like, materials: Materials | null) {
  const out: THREE.Mesh[] = []
  for (const kind of ['solid', 'translucent'] as const) {
    const data = mesh[kind]
    if (!data) continue
    const object = new THREE.Mesh(createGeometry(data), materials?.[kind])
    object.userData.kind = kind
    object.position.copy(position)
    object.scale.setScalar(1 / 16) // vertices are in 1/16 of a block
    object.updateMatrix()
    object.matrixAutoUpdate = false
    out.push(object)
  }
  return out
}

function createGeometry({ position, tex, index }: MeshData): THREE.BufferGeometry {
  const geometry = new THREE.BufferGeometry()
  geometry.setAttribute('position', new THREE.BufferAttribute(position, 4))
  geometry.setAttribute('tex', new THREE.BufferAttribute(tex, 4))
  geometry.setIndex(new THREE.BufferAttribute(index, 1))
  // The whole section, so there is no need to scan the vertices.
  geometry.boundingSphere = new THREE.Sphere(new THREE.Vector3(128, 128, 128), 222)
  return geometry
}
