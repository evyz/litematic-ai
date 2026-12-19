// A class describes how a kind of block behaves, not one block on the map.
// The map itself stores only numbers from the palette.

export type Face = 'up' | 'down' | 'north' | 'south' | 'west' | 'east'
export type Vec3 = [number, number, number]
export type FaceTextures = Record<Face, string>

/** Coordinates are in 1/16 of a block, as in Minecraft models. */
export interface Box {
  from: Vec3
  to: Vec3
  textures: FaceTextures
  /** Faces hidden by another box of the same block. */
  skip?: Face[]
  /** Faces with the texture turned by 90 degrees. */
  turned?: Face[]
  /** Texture area [u0, v0, u1, v1]. By default it follows the box position. */
  uv?: Partial<Record<Face, [number, number, number, number]>>
}

export interface BlockModel {
  boxes: Box[]
  /** Texture of two crossed planes: grass, flowers. */
  cross?: string
  /** Replaces boxes when the same block is above: water without gaps between layers. */
  covered?: Box[]
}

export interface BlockState {
  /** For example "minecraft:oak_stairs". */
  name: string
  props: Record<string, string>
}

/** solid: no holes, cutout: fully transparent pixels, translucent: glass and water. */
export type RenderKind = 'solid' | 'cutout' | 'translucent'

export abstract class BlockType {
  readonly render: RenderKind = 'solid'

  constructor(
    readonly name: string,
    readonly textures: FaceTextures,
  ) {}

  abstract geometry(state: BlockState): BlockModel

  /** Such a block hides the neighbour faces that touch it. */
  isOpaqueFullCube(_state: BlockState): boolean {
    return false
  }

  /** True for glass and water: faces between two such blocks are not drawn. */
  get joinsWithSame(): boolean {
    return this.render === 'translucent'
  }
}

export function parseState(key: string): BlockState {
  const [name, list] = key.replace(/]$/, '').split('[') as [string, string | undefined]
  const props: Record<string, string> = {}
  for (const pair of list?.split(',') ?? []) {
    const [k, v] = pair.split('=')
    props[k!] = v!
  }
  return { name, props }
}

export function faces(side: string, top = side, bottom = top): FaceTextures {
  return { up: top, down: bottom, north: side, south: side, west: side, east: side }
}

export function box(from: Vec3, to: Vec3, textures: FaceTextures, extra?: Partial<Box>): Box {
  return { from, to, textures, ...extra }
}

const CLOCKWISE: Record<Face, Face> = {
  up: 'up', down: 'down', north: 'east', east: 'south', south: 'west', west: 'north',
}
const TURNS: Record<string, number> = { north: 0, east: 1, south: 2, west: 3 }

/** Models are written for facing=north and turned around the vertical axis. */
export function faceTowards(boxes: Box[], facing: string | undefined): Box[] {
  let out = boxes
  for (let i = 0; i < (TURNS[facing ?? 'north'] ?? 0); i++) out = out.map(turnClockwise)
  return out
}

function turnClockwise(b: Box): Box {
  const turnKeys = <T>(record: Partial<Record<Face, T>>) =>
    Object.fromEntries(Object.entries(record).map(([f, v]) => [CLOCKWISE[f as Face], v])) as Record<Face, T>
  return {
    from: [16 - b.to[2], b.from[1], b.from[0]],
    to: [16 - b.from[2], b.to[1], b.to[0]],
    textures: turnKeys(b.textures),
    skip: b.skip?.map((f) => CLOCKWISE[f]),
    turned: b.turned?.map((f) => CLOCKWISE[f]),
    uv: b.uv && turnKeys(b.uv),
  }
}

/** Mirrors boxes vertically: half=top is half=bottom upside down, facing stays the same. */
export function upsideDown(boxes: Box[]): Box[] {
  return boxes.map((b) => ({
    ...b,
    from: [b.from[0], 16 - b.to[1], b.from[2]],
    to: [b.to[0], 16 - b.from[1], b.to[2]],
    textures: { ...b.textures, up: b.textures.down, down: b.textures.up },
    skip: b.skip?.map((f) => (f === 'up' ? 'down' : f === 'down' ? 'up' : f)),
  }))
}
