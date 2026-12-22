import * as THREE from 'three'
import type { TextureRequest } from '../mesher/compile'
import { drawPlaceholder } from './placeholder'

/** A texture pack chosen by the user. Its textures go first, the rest come from the bundled pack. */
export interface TexturePack {
  id: string
  name: string
  /** Full names, like minecraft:stone, so missing textures cost no requests. */
  names: ReadonlySet<string>
  url: (name: string) => string
}

let pack: TexturePack | null = null
const listeners = new Set<() => void>()

export const texturePack = () => pack

/** Open maps load their textures again, without building the chunks again. */
export function setTexturePack(next: TexturePack | null) {
  if (next?.id === pack?.id) return
  pack = next
  for (const listener of listeners) listener()
}

export function onTexturePackChange(listener: () => void) {
  listeners.add(listener)
  return () => void listeners.delete(listener)
}

// The bundled pack, known at build time.
const bundled = import.meta.glob<string>('/assets/*/textures/block/*.png', {
  query: '?url', import: 'default', eager: true,
})

/** Where a texture can be found, the best first. */
function sources(name: string): string[] {
  const [namespace, texture] = name.split(':')
  const urls = [bundled[`/assets/${namespace}/textures/block/${texture}.png`]]
  if (pack?.names.has(name)) urls.unshift(pack.url(name))
  return urls.filter((url) => url !== undefined)
}

/** Textures of packs are 16, 32, 64 or 128 pixels wide. Larger ones are made smaller. */
const MIN_SIZE = 16
const MAX_SIZE = 128

/** Grayscale in real packs: the game colors them by biome. These are the plains colors. */
const TINTS: [RegExp, [number, number, number]][] = [
  [/:(grass_block_top|short_grass|tall_grass_\w+|fern|large_fern_\w+|sugar_cane)$/, [0x91, 0xbd, 0x59]],
  [/:spruce_leaves$/, [0x61, 0x99, 0x61]],
  [/:birch_leaves$/, [0x80, 0xa7, 0x55]],
  [/:((dark_)?oak|jungle|acacia|mangrove)_leaves$|:vine$/, [0x77, 0xab, 0x2f]],
  [/:lily_pad$/, [0x20, 0x80, 0x30]],
  [/:water_still$/, [0x3f, 0x76, 0xe4]],
]

/**
 * One layer per texture. Unlike in an atlas, textures never bleed into each other,
 * so mipmaps work and the texture can repeat on merged faces. All layers have the size of the largest texture.
 */
export async function createTextureArray(requests: TextureRequest[]): Promise<THREE.DataArrayTexture> {
  const images = await Promise.all(requests.map(loadImage))
  const size = layerSize(images.map((image) => image.width))
  const count = Math.max(1, requests.length)
  const layerBytes = size * size * 4
  const data = new Uint8Array(layerBytes * count)
  images.forEach((image, i) => {
    const layer = data.subarray(i * layerBytes, (i + 1) * layerBytes)
    layer.set(drawLayer(image, requests[i]!, size))
    fillHoles(layer)
  })

  const texture = new THREE.DataArrayTexture(data, size, size, count)
  texture.wrapS = texture.wrapT = THREE.RepeatWrapping
  texture.magFilter = THREE.NearestFilter
  texture.minFilter = THREE.NearestMipmapLinearFilter
  texture.generateMipmaps = true
  texture.needsUpdate = true
  return texture
}

/** The smallest power of two that fits the widest texture, so mipmaps stay exact. */
export function layerSize(widths: number[]): number {
  let size = MIN_SIZE
  while (size < MAX_SIZE && widths.some((width) => width > size)) size *= 2
  return size
}

/** Transparent pixels are usually black and would darken the edges in mipmaps. */
function fillHoles(layer: Uint8Array) {
  const sum = [0, 0, 0]
  let visible = 0
  for (let i = 0; i < layer.length; i += 4) {
    if (layer[i + 3] === 0) continue
    visible++
    for (let k = 0; k < 3; k++) sum[k]! += layer[i + k]!
  }
  if (!visible) return
  for (let i = 0; i < layer.length; i += 4) {
    if (layer[i + 3] === 0) for (let k = 0; k < 3; k++) layer[i + k] = sum[k]! / visible
  }
}

/** A square texture of the given size, for the block icons. */
export async function loadLayer(request: TextureRequest, size = MIN_SIZE): Promise<Uint8ClampedArray> {
  return drawLayer(await loadImage(request), request, size)
}

type Image = ImageBitmap | ImageData

/** From the chosen pack, from the bundled one, or generated. */
async function loadImage(request: TextureRequest): Promise<Image> {
  for (const url of sources(request.name)) {
    try {
      const response = await fetch(url)
      if (!response.ok) throw new Error(`status ${response.status}`)
      return await createImageBitmap(await response.blob())
    } catch (error) {
      console.warn(`Cannot load texture ${request.name} from ${url}`, error)
    }
  }
  return new ImageData(new Uint8ClampedArray(drawPlaceholder(request)), MIN_SIZE, MIN_SIZE)
}

function drawLayer(image: Image, request: TextureRequest, size: number): Uint8ClampedArray {
  const ctx = new OffscreenCanvas(size, size).getContext('2d')!
  ctx.imageSmoothingEnabled = false
  if (image instanceof ImageData) {
    const small = new OffscreenCanvas(image.width, image.height)
    small.getContext('2d')!.putImageData(image, 0, 0)
    ctx.drawImage(small, 0, 0, size, size)
  } else {
    // Animated textures are a vertical strip of frames: take the first one.
    ctx.drawImage(image, 0, 0, image.width, image.width, 0, 0, size, size)
    image.close()
  }
  const pixels = ctx.getImageData(0, 0, size, size).data
  const tint = TINTS.find(([pattern]) => pattern.test(request.name))?.[1]
  if (tint) for (let i = 0; i < pixels.length; i++) if (i % 4 < 3) pixels[i] = (pixels[i]! * tint[i % 4]!) / 255
  return pixels
}
