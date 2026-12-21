import * as THREE from 'three'
import type { TextureRequest } from '../mesher/compile'
import { drawPlaceholder } from './placeholder'

// Known at build time, so missing textures cost no requests.
const files = import.meta.glob<string>('/assets/*/textures/block/*.png', {
  query: '?url', import: 'default', eager: true,
})

const SIZE = 16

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
 * so mipmaps work and the texture can repeat on merged faces.
 */
export async function createTextureArray(requests: TextureRequest[]): Promise<THREE.DataArrayTexture> {
  const count = Math.max(1, requests.length)
  const layerBytes = SIZE * SIZE * 4
  const data = new Uint8Array(layerBytes * count)
  const layers = await Promise.all(requests.map(loadLayer))
  layers.forEach((pixels, i) => {
    const layer = data.subarray(i * layerBytes, (i + 1) * layerBytes)
    layer.set(pixels)
    fillHoles(layer)
  })

  const texture = new THREE.DataArrayTexture(data, SIZE, SIZE, count)
  texture.wrapS = texture.wrapT = THREE.RepeatWrapping
  texture.magFilter = THREE.NearestFilter
  texture.minFilter = THREE.NearestMipmapLinearFilter
  texture.generateMipmaps = true
  texture.needsUpdate = true
  return texture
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

/** Pixels of one 16x16 texture: from a texture pack if it has one, otherwise generated. */
export async function loadLayer(request: TextureRequest): Promise<ArrayLike<number>> {
  const [namespace, name] = request.name.split(':')
  const url = files[`/assets/${namespace}/textures/block/${name}.png`]
  if (!url) return drawPlaceholder(request)
  try {
    const bitmap = await createImageBitmap(await (await fetch(url)).blob())
    const ctx = new OffscreenCanvas(SIZE, SIZE).getContext('2d')!
    ctx.imageSmoothingEnabled = false
    // Animated textures are a vertical strip of frames: take the first one.
    ctx.drawImage(bitmap, 0, 0, bitmap.width, bitmap.width, 0, 0, SIZE, SIZE)
    bitmap.close()
    const pixels = ctx.getImageData(0, 0, SIZE, SIZE).data
    const tint = TINTS.find(([pattern]) => pattern.test(request.name))?.[1]
    return tint ? pixels.map((v, i) => (i % 4 < 3 ? (v * tint[i % 4]!) / 255 : v)) : pixels
  } catch (error) {
    console.warn(`Cannot load texture ${request.name}`, error)
    return drawPlaceholder(request)
  }
}
