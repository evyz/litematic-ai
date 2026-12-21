import { blockType } from '../blocks/registry'
import { parseState, type BlockType, type Box, type Face } from '../blocks/types'

// Turns the map palette into ready-made quads once, so that meshing a chunk is only copying them.

/** Order matters: the mesher uses these indices to find the neighbour. */
export const DIRECTIONS: { face: Face; offset: [number, number, number]; shade: number }[] = [
  { face: 'west', offset: [-1, 0, 0], shade: 0.6 },
  { face: 'east', offset: [1, 0, 0], shade: 0.6 },
  { face: 'down', offset: [0, -1, 0], shade: 0.5 },
  { face: 'up', offset: [0, 1, 0], shade: 1 },
  { face: 'north', offset: [0, 0, -1], shade: 0.8 },
  { face: 'south', offset: [0, 0, 1], shade: 0.8 },
]

export interface Quad {
  /** 4 corners, counter-clockwise from outside: x, y, z in 1/16 of a block. */
  corners: number[]
  /** 4 corners: u, v in 1/16 of a texture, v goes down. */
  uv: number[]
  layer: number
  /** Brightness 0-255, depends on the direction as in Minecraft. */
  shade: number
  /** Index in DIRECTIONS of the neighbour that can hide this quad, or -1. */
  neighbour: number
  /** Index in DIRECTIONS of where it looks, -1 for a diagonal one. */
  direction: number
  /** Quads that cover the whole block and look the same have one non-zero number, so they can be merged. */
  merge: number
}

export interface CompiledBlock {
  quads: Quad[]
  /** Used instead of quads when the same fluid is above. */
  covered?: Quad[]
  opaque: boolean
  translucent: boolean
  /** Faces between blocks of one non-zero group are not drawn. */
  group: number
}

/** How to paint a placeholder if the texture pack has no such file. */
export type TextureKind = 'solid' | 'cutout' | 'translucent' | 'plant'
export interface TextureRequest {
  name: string
  kind: TextureKind
}

export interface CompiledPalette {
  blocks: CompiledBlock[]
  /** The index is the layer in the texture array. */
  textures: TextureRequest[]
}

export function compilePalette(palette: string[]): CompiledPalette {
  const textures: TextureRequest[] = []
  const layers = new Map<string, number>()
  const groups = new Map<string, number>()
  const merges = new Map<string, number>()

  const layerOf = (name: string, kind: TextureKind) => {
    let layer = layers.get(name)
    if (layer === undefined) {
      layer = textures.length
      layers.set(name, layer)
      textures.push({ name, kind })
    }
    return layer
  }
  const groupOf = (type: BlockType) => {
    if (!type.joinsWithSame) return 0
    if (!groups.has(type.name)) groups.set(type.name, groups.size + 1)
    return groups.get(type.name)!
  }

  const mergeOf = (quad: Quad, translucent: boolean) => {
    if (!coversBlock(quad)) return 0
    // Solid and translucent quads go to different meshes.
    const key = [translucent, quad.layer, quad.shade, ...quad.corners, ...quad.uv].join()
    if (!merges.has(key)) merges.set(key, merges.size + 1)
    return merges.get(key)!
  }

  const blocks = palette.map((key) => {
    const state = parseState(key)
    const type = blockType(state.name)
    const model = type.geometry(state)
    const compile = (boxes: Box[]) => boxes
      .flatMap((b) => boxQuads(b, (name) => layerOf(name, type.render)))
      .map((quad) => ({ ...quad, merge: mergeOf(quad, type.render === 'translucent') }))
    const quads = compile(model.boxes)
    if (model.cross) quads.push(...crossQuads(layerOf(model.cross, 'plant')))
    return {
      quads,
      covered: model.covered && compile(model.covered),
      opaque: type.isOpaqueFullCube(state),
      translucent: type.render === 'translucent',
      group: groupOf(type),
    }
  })
  return { blocks, textures }
}

function boxQuads(b: Box, layerOf: (name: string) => number): Quad[] {
  const quads: Quad[] = []
  DIRECTIONS.forEach(({ face, shade }, direction) => {
    if (b.skip?.includes(face)) return
    const { corners, area } = faceOf(b, face)
    const [u0, v0, u1, v1] = b.uv?.[face] ?? area
    let uv = [u0, v1, u1, v1, u1, v0, u0, v0]
    if (b.turned?.includes(face)) {
      uv = [0, 2, 4, 6].flatMap((i) => [uv[i + 1]!, 16 - uv[i]!])
    }
    quads.push({
      corners, uv, shade: Math.round(shade * 255),
      layer: layerOf(b.textures[face]),
      neighbour: touchesBorder(b, face) ? direction : -1,
      direction, merge: 0,
    })
  })
  return quads
}

/** Whether the quad and its texture take a whole side of the block, at any depth. */
function coversBlock({ corners, uv, direction }: Quad): boolean {
  const whole = (v: number) => v === 0 || v === 16
  const flat = direction >> 1 // directions go in pairs: x, y, z
  // Two corners in the same place would mean that the texture is only a line.
  const spans = uv[0] !== uv[4] && uv[1] !== uv[5]
  return spans && uv.every(whole) && corners.every((v, i) => i % 3 === flat || whole(v))
}

function touchesBorder(b: Box, face: Face): boolean {
  switch (face) {
    case 'west': return b.from[0] === 0
    case 'east': return b.to[0] === 16
    case 'down': return b.from[1] === 0
    case 'up': return b.to[1] === 16
    case 'north': return b.from[2] === 0
    case 'south': return b.to[2] === 16
  }
}

/** Corners go bottom-left, bottom-right, top-right, top-left as seen from outside. */
function faceOf({ from, to }: Box, face: Face): { corners: number[]; area: [number, number, number, number] } {
  const [x0, y0, z0] = from
  const [x1, y1, z1] = to
  switch (face) {
    case 'south':
      return { corners: [x0, y0, z1, x1, y0, z1, x1, y1, z1, x0, y1, z1], area: [x0, 16 - y1, x1, 16 - y0] }
    case 'north':
      return { corners: [x1, y0, z0, x0, y0, z0, x0, y1, z0, x1, y1, z0], area: [16 - x1, 16 - y1, 16 - x0, 16 - y0] }
    case 'east':
      return { corners: [x1, y0, z1, x1, y0, z0, x1, y1, z0, x1, y1, z1], area: [16 - z1, 16 - y1, 16 - z0, 16 - y0] }
    case 'west':
      return { corners: [x0, y0, z0, x0, y0, z1, x0, y1, z1, x0, y1, z0], area: [z0, 16 - y1, z1, 16 - y0] }
    case 'up':
      return { corners: [x0, y1, z1, x1, y1, z1, x1, y1, z0, x0, y1, z0], area: [x0, z0, x1, z1] }
    case 'down':
      return { corners: [x0, y0, z0, x1, y0, z0, x1, y0, z1, x0, y0, z1], area: [x0, 16 - z1, x1, 16 - z0] }
  }
}

/** Two diagonal planes, each visible from both sides. */
function crossQuads(layer: number): Quad[] {
  const uv = [0, 16, 16, 16, 16, 0, 0, 0]
  const planes: [number, number, number, number][] = [
    [1, 1, 15, 15], [15, 15, 1, 1], [1, 15, 15, 1], [15, 1, 1, 15],
  ]
  return planes.map(([x0, z0, x1, z1]) => ({
    corners: [x0, 0, z0, x1, 0, z1, x1, 16, z1, x0, 16, z0],
    uv, layer, shade: 230, neighbour: -1, direction: -1, merge: 0,
  }))
}
