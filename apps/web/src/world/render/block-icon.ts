import { blockType } from '../blocks/registry'
import { parseState, type Box } from '../blocks/types'
import { loadLayer, onTexturePackChange } from './textures'

const SIZE = 32

const icons = new Map<string, Promise<string | null>>()
onTexturePackChange(() => icons.clear())

/**
 * A small picture of a block for lists: a cube seen from above, or a flat picture for plants.
 * Uses the same textures as the map. Null for blocks that cannot be seen, like air.
 */
export function blockIcon(name: string): Promise<string | null> {
  const key = name.includes(':') ? name : `minecraft:${name}`
  let icon = icons.get(key)
  if (!icon) {
    icon = draw(key).catch((error: unknown) => {
      console.warn(`Cannot draw an icon for ${key}`, error)
      return null
    })
    icons.set(key, icon)
  }
  return icon
}

async function draw(key: string): Promise<string | null> {
  const state = parseState(key)
  const type = blockType(state.name)
  const model = type.geometry(state)
  const canvas = document.createElement('canvas')
  canvas.width = canvas.height = SIZE
  const ctx = canvas.getContext('2d')!
  ctx.imageSmoothingEnabled = false

  const box: Box | undefined = model.boxes[0]
  if (!box) {
    if (!model.cross) return null
    const plant = await face(model.cross, 'plant', 1)
    ctx.drawImage(plant, 0, 0, SIZE, SIZE)
    return canvas.toDataURL()
  }

  const kind = type.render
  const [top, left, right] = await Promise.all([
    face(box.textures.up, kind, 1),
    face(box.textures.south, kind, 0.8),
    face(box.textures.east, kind, 0.62),
  ])
  // Each face is a 16x16 texture moved onto its side of the cube.
  ctx.setTransform(1, 0.5, -1, 0.5, 16, 0)
  ctx.drawImage(top, 0, 0)
  ctx.setTransform(1, 0.5, 0, 1, 0, 8)
  ctx.drawImage(left, 0, 0)
  ctx.setTransform(1, -0.5, 0, 1, 16, 16)
  ctx.drawImage(right, 0, 0)
  return canvas.toDataURL()
}

/** One texture with shading, as the map darkens the sides of blocks. */
async function face(name: string, kind: 'solid' | 'cutout' | 'translucent' | 'plant', light: number) {
  const pixels = new Uint8ClampedArray(await loadLayer({ name, kind }))
  for (let i = 0; i < pixels.length; i += 4) {
    for (let k = 0; k < 3; k++) pixels[i + k] = pixels[i + k]! * light
  }
  const canvas = document.createElement('canvas')
  canvas.width = canvas.height = 16
  canvas.getContext('2d')!.putImageData(new ImageData(pixels, 16, 16), 0, 0)
  return canvas
}
