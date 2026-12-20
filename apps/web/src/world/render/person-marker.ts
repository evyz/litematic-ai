import * as THREE from 'three'

const LABEL_HEIGHT = 0.045 // of the screen, the same at any distance

/** A small camera that looks to -Z, with a name that is visible through walls. */
export function createPersonMarker(name: string, color: string): THREE.Group {
  const body = new THREE.Mesh(
    new THREE.BoxGeometry(0.5, 0.5, 0.5),
    new THREE.MeshBasicMaterial({ color }),
  )
  const view = new THREE.Mesh(
    // A pyramid with the top in the camera and the base in front of it.
    new THREE.ConeGeometry(0.7, 1, 4, 1, true).rotateY(Math.PI / 4).rotateX(Math.PI / 2).translate(0, 0, -0.65),
    new THREE.MeshBasicMaterial({ color, transparent: true, opacity: 0.45, side: THREE.DoubleSide, depthWrite: false }),
  )
  const group = new THREE.Group()
  group.add(body, view, createLabel(name, color))
  return group
}

export function disposePersonMarker(marker: THREE.Group) {
  for (const child of marker.children) {
    if (child instanceof THREE.Sprite) {
      child.material.map?.dispose()
      child.material.dispose() // all sprites share one geometry
    } else if (child instanceof THREE.Mesh) {
      child.geometry.dispose()
      child.material.dispose()
    }
  }
}

function createLabel(name: string, color: string) {
  const canvas = document.createElement('canvas')
  const context = canvas.getContext('2d')!
  const font = '600 36px system-ui, sans-serif'
  context.font = font
  canvas.width = Math.ceil(context.measureText(name).width) + 36
  canvas.height = 56
  context.font = font // a new size resets the canvas
  context.fillStyle = color
  context.roundRect(0, 0, canvas.width, canvas.height, 14)
  context.fill()
  context.fillStyle = '#fff'
  context.textBaseline = 'middle'
  context.fillText(name, 18, canvas.height / 2 + 2)

  const texture = new THREE.CanvasTexture(canvas)
  texture.colorSpace = THREE.SRGBColorSpace
  const label = new THREE.Sprite(new THREE.SpriteMaterial({ map: texture, sizeAttenuation: false, depthTest: false }))
  label.scale.set((LABEL_HEIGHT * canvas.width) / canvas.height, LABEL_HEIGHT, 1)
  label.position.y = 0.6
  label.center.set(0.5, 0) // the bottom is above the camera
  label.renderOrder = 10
  return label
}
