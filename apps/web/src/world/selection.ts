import * as THREE from 'three'

export type Vec3 = [number, number, number]

/** Two opposite corners in any order, both inclusive. */
export interface Box {
  from: Vec3
  to: Vec3
}

export function boxSize({ from, to }: Box): Vec3 {
  return from.map((v, i) => Math.abs(v - to[i]!) + 1) as Vec3
}

/** The selected area: edges are visible through blocks, the faces are slightly tinted. */
export class SelectionBox {
  readonly object = new THREE.Group()
  private readonly geometry = new THREE.BoxGeometry(1, 1, 1)
  private readonly edges = new THREE.EdgesGeometry(this.geometry)
  private readonly fill = new THREE.MeshBasicMaterial({
    color: '#ffd24a', transparent: true, opacity: 0.12, depthWrite: false,
  })
  private readonly line = new THREE.LineBasicMaterial({ color: '#ffd24a', depthTest: false, transparent: true })

  constructor() {
    const lines = new THREE.LineSegments(this.edges, this.line)
    lines.renderOrder = 1
    this.object.add(new THREE.Mesh(this.geometry, this.fill), lines)
    this.object.visible = false
  }

  show(box: Box | null) {
    this.object.visible = box !== null
    if (!box) return
    const size = boxSize(box)
    const corner = box.from.map((v, i) => Math.min(v, box.to[i]!))
    this.object.position.set(corner[0]! + size[0] / 2, corner[1]! + size[1] / 2, corner[2]! + size[2] / 2)
    // A bit larger than the blocks, otherwise the faces flicker.
    this.object.scale.set(size[0] + 0.02, size[1] + 0.02, size[2] + 0.02)
  }

  dispose() {
    this.geometry.dispose()
    this.edges.dispose()
    this.fill.dispose()
    this.line.dispose()
  }
}
