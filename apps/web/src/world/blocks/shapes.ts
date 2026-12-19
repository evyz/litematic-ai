import {
  BlockType, box, faceTowards, faces, upsideDown,
  type BlockModel, type BlockState, type Box, type Face, type FaceTextures, type RenderKind, type Vec3,
} from './types'

const SIDES = ['north', 'east', 'south', 'west'] as const

export class CubeBlock extends BlockType {
  constructor(name: string, textures: FaceTextures, override readonly render: RenderKind = 'solid') {
    super(name, textures)
  }
  geometry(_state: BlockState): BlockModel {
    return { boxes: [box([0, 0, 0], [16, 16, 16], this.textures)] }
  }
  override isOpaqueFullCube() {
    return this.render === 'solid'
  }
}

/** Furnace, chest of drawers: textures are given for facing=north, the block may also face up or down. */
export class FacingCubeBlock extends CubeBlock {
  override geometry({ props }: BlockState): BlockModel {
    const { north: front, south: back, west: side } = this.textures
    if (props.facing === 'up' || props.facing === 'down') {
      const textures = props.facing === 'up' ? faces(side, front, back) : faces(side, back, front)
      return { boxes: [box([0, 0, 0], [16, 16, 16], textures)] }
    }
    return { boxes: faceTowards(super.geometry({ name: this.name, props }).boxes, props.facing) }
  }
}

/** Logs and other blocks with an axis. */
export class PillarBlock extends CubeBlock {
  override geometry({ props }: BlockState): BlockModel {
    const { up: end, north: side } = this.textures
    let textures = this.textures
    let turned: Face[] = []
    if (props.axis === 'x') {
      textures = { up: side, down: side, north: side, south: side, west: end, east: end }
      turned = ['up', 'down', 'north', 'south']
    } else if (props.axis === 'z') {
      textures = { up: side, down: side, north: end, south: end, west: side, east: side }
      turned = ['west', 'east']
    }
    return { boxes: [box([0, 0, 0], [16, 16, 16], textures, { turned })] }
  }
}

export class SlabBlock extends BlockType {
  geometry({ props }: BlockState): BlockModel {
    const from = props.type === 'top' ? 8 : 0
    const to = props.type === 'bottom' || !props.type ? 8 : 16
    return { boxes: [box([0, from, 0], [16, to, 16], this.textures)] }
  }
  override isOpaqueFullCube({ props }: BlockState) {
    return props.type === 'double'
  }
}

/** facing points to the high side. Left and right are as seen when looking in that direction. */
export class StairsBlock extends BlockType {
  geometry({ props }: BlockState): BlockModel {
    const part = (from: Vec3, to: Vec3) => box(from, to, this.textures, { skip: ['down'] })
    const back = part([0, 8, 0], [16, 16, 8])
    const steps: Record<string, Box[]> = {
      straight: [back],
      outer_left: [part([0, 8, 0], [8, 16, 8])],
      outer_right: [part([8, 8, 0], [16, 16, 8])],
      inner_left: [back, part([0, 8, 8], [8, 16, 16])],
      inner_right: [back, part([8, 8, 8], [16, 16, 16])],
    }
    const base = box([0, 0, 0], [16, 8, 16], this.textures)
    const boxes = faceTowards([base, ...(steps[props.shape ?? 'straight'] ?? steps.straight!)], props.facing)
    return { boxes: props.half === 'top' ? upsideDown(boxes) : boxes }
  }
}

/** Any block whose shape does not depend on neighbours: carpet, bed, flower pot. */
export class BoxBlock extends BlockType {
  constructor(
    name: string,
    textures: FaceTextures,
    private readonly shape: [Vec3, Vec3][],
    override readonly render: RenderKind = 'solid',
  ) {
    super(name, textures)
  }
  geometry({ props }: BlockState): BlockModel {
    return { boxes: faceTowards(this.shape.map(([from, to]) => box(from, to, this.textures)), props.facing) }
  }
}

/** A thin chain-like block that follows its axis. */
export class ThinPillarBlock extends BlockType {
  geometry({ props }: BlockState): BlockModel {
    const shape: Record<string, [Vec3, Vec3]> = {
      x: [[0, 7, 7], [16, 9, 9]],
      y: [[7, 0, 7], [9, 16, 9]],
      z: [[7, 7, 0], [9, 9, 16]],
    }
    const [from, to] = shape[props.axis ?? 'y'] ?? shape.y!
    return { boxes: [box(from, to, this.textures)] }
  }
}

export class CrossBlock extends BlockType {
  override readonly render = 'cutout'
  geometry(): BlockModel {
    return { boxes: [], cross: this.textures.north }
  }
}

/** Two blocks high, each half has its own texture. */
export class TallPlantBlock extends BlockType {
  override readonly render = 'cutout'
  geometry({ props }: BlockState): BlockModel {
    return { boxes: [], cross: props.half === 'upper' ? this.textures.up : this.textures.down }
  }
}

/** A flower pot with a plant. */
export class PottedBlock extends BlockType {
  override readonly render = 'cutout'
  constructor(name: string, pot: FaceTextures, private readonly plant: string) {
    super(name, pot)
  }
  geometry(): BlockModel {
    return { boxes: [box([5, 0, 5], [11, 6, 11], this.textures)], cross: this.plant }
  }
}

export class TorchBlock extends BlockType {
  geometry({ name, props }: BlockState): BlockModel {
    const side: [number, number, number, number] = [7, 6, 9, 16]
    const uv: Box['uv'] = { north: side, south: side, west: side, east: side, up: [7, 6, 9, 8], down: [7, 13, 9, 15] }
    const onWall = name.endsWith('wall_torch')
    return {
      boxes: onWall
        ? faceTowards([box([7, 3, 13], [9, 13, 15], this.textures, { uv })], props.facing)
        : [box([7, 0, 7], [9, 10, 9], this.textures, { uv })],
    }
  }
}

export class LanternBlock extends BlockType {
  geometry({ props }: BlockState): BlockModel {
    const y = props.hanging === 'true' ? 1 : 0
    const side: [number, number, number, number] = [0, 2, 6, 9]
    const end: [number, number, number, number] = [0, 9, 6, 15]
    const uv = { north: side, south: side, west: side, east: side, up: end, down: end }
    const boxes = [
      box([5, y, 5], [11, y + 7, 11], this.textures, { uv }),
      box([6, y + 7, 6], [10, y + 9, 10], this.textures, { uv: { up: [1, 10, 5, 14] } }),
    ]
    if (props.hanging === 'true') boxes.push(box([7, 10, 7], [9, 16, 9], this.textures))
    return { boxes }
  }
}

/** Glass panes and iron bars. */
export class PaneBlock extends BlockType {
  constructor(name: string, textures: FaceTextures, override readonly render: RenderKind) {
    super(name, textures)
  }
  override get joinsWithSame() {
    return false
  }
  geometry({ props }: BlockState): BlockModel {
    const connected = SIDES.filter((side) => props[side] === 'true')
    const arm = box([7, 0, 0], [9, 16, 7], this.textures, { skip: ['south'] })
    return {
      boxes: [
        box([7, 0, 7], [9, 16, 9], this.textures, { skip: [...connected] }),
        ...connected.flatMap((side) => faceTowards([arm], side)),
      ],
    }
  }
}

export class FenceBlock extends BlockType {
  geometry({ props }: BlockState): BlockModel {
    const arms = [
      box([7, 6, 0], [9, 9, 6], this.textures, { skip: ['south'] }),
      box([7, 12, 0], [9, 15, 6], this.textures, { skip: ['south'] }),
    ]
    return {
      boxes: [
        box([6, 0, 6], [10, 16, 10], this.textures),
        ...SIDES.filter((side) => props[side] === 'true').flatMap((side) => faceTowards(arms, side)),
      ],
    }
  }
}

export class FenceGateBlock extends BlockType {
  geometry({ props }: BlockState): BlockModel {
    const y = props.in_wall === 'true' ? -3 : 0
    const part = (from: Vec3, to: Vec3) =>
      box([from[0], from[1] + y, from[2]], [to[0], to[1] + y, to[2]], this.textures)
    const posts = [part([0, 5, 7], [2, 16, 9]), part([14, 5, 7], [16, 16, 9])]
    const bars = props.open === 'true'
      ? [0, 14].flatMap((x) => [part([x, 6, 1], [x + 2, 9, 7]), part([x, 12, 1], [x + 2, 15, 7])])
      : [part([2, 6, 7], [14, 9, 9]), part([2, 12, 7], [14, 15, 9]), part([6, 9, 7], [10, 12, 9])]
    return { boxes: faceTowards([...posts, ...bars], props.facing) }
  }
}

/** Cobblestone wall and the like. Sides are none, low or tall; old versions use true and false. */
export class WallBlock extends BlockType {
  geometry({ props }: BlockState): BlockModel {
    const boxes = SIDES.flatMap((side) => {
      const value = props[side]
      if (!value || value === 'none' || value === 'false') return []
      return faceTowards([box([5, 0, 0], [11, value === 'tall' ? 16 : 14, 8], this.textures)], side)
    })
    if (props.up !== 'false') boxes.push(box([4, 0, 4], [12, 16, 12], this.textures))
    return { boxes }
  }
}

export class TrapdoorBlock extends BlockType {
  override readonly render = 'cutout'
  geometry({ props }: BlockState): BlockModel {
    if (props.open === 'true') {
      return { boxes: faceTowards([box([0, 0, 13], [16, 16, 16], this.textures)], props.facing) }
    }
    const y = props.half === 'top' ? 13 : 0
    return { boxes: [box([0, y, 0], [16, y + 3, 16], this.textures)] }
  }
}

export class DoorBlock extends BlockType {
  override readonly render = 'cutout'
  constructor(name: string, private readonly lower: FaceTextures, private readonly upper: FaceTextures) {
    super(name, lower)
  }
  geometry({ props }: BlockState): BlockModel {
    const closed = box([0, 0, 13], [16, 16, 16], props.half === 'upper' ? this.upper : this.lower)
    let side = SIDES.indexOf((props.facing ?? 'north') as (typeof SIDES)[number])
    if (props.open === 'true') side += props.hinge === 'right' ? 3 : 1
    return { boxes: faceTowards([closed], SIDES[side % 4]) }
  }
}

/** Buttons and levers: on the floor, on the ceiling or on a wall behind the facing side. */
export class AttachedBlock extends BlockType {
  constructor(name: string, textures: FaceTextures, private readonly size: Vec3) {
    super(name, textures)
  }
  geometry({ props }: BlockState): BlockModel {
    const [w, h, depth] = this.size
    const x: [number, number] = [8 - w / 2, 8 + w / 2]
    const across: [number, number] = [8 - h / 2, 8 + h / 2]
    const boxes =
      props.face === 'floor' ? [box([x[0], 0, across[0]], [x[1], depth, across[1]], this.textures)]
      : props.face === 'ceiling' ? [box([x[0], 16 - depth, across[0]], [x[1], 16, across[1]], this.textures)]
      : [box([x[0], across[0], 16 - depth], [x[1], across[1], 16], this.textures)]
    return { boxes: faceTowards(boxes, props.facing) }
  }
}

/** Vines and glow lichen: a thin layer on every side marked true. */
export class LayerBlock extends BlockType {
  override readonly render = 'cutout'
  geometry({ props }: BlockState): BlockModel {
    const boxes = SIDES.filter((side) => props[side] === 'true').flatMap((side) =>
      faceTowards([box([0, 0, 0], [16, 16, 1], this.textures)], side))
    if (props.up === 'true') boxes.push(box([0, 15, 0], [16, 16, 16], this.textures))
    if (props.down === 'true') boxes.push(box([0, 0, 0], [16, 1, 16], this.textures))
    return { boxes }
  }
}

export class SnowBlock extends BlockType {
  geometry({ props }: BlockState): BlockModel {
    return { boxes: [box([0, 0, 0], [16, Number(props.layers ?? 1) * 2, 16], this.textures)] }
  }
}

/** Water and lava. level=0 is a source, 1-7 flow and get lower, 8 and above fall down. */
export class FluidBlock extends BlockType {
  constructor(name: string, textures: FaceTextures, override readonly render: RenderKind) {
    super(name, textures)
  }
  override get joinsWithSame() {
    return true
  }
  geometry({ props }: BlockState): BlockModel {
    const level = Number(props.level ?? 0)
    const height = level >= 8 ? 16 : Math.max(2, 14 - level * 2)
    const full = [box([0, 0, 0], [16, 16, 16], this.textures)]
    return { boxes: [box([0, 0, 0], [16, height, 16], this.textures)], covered: full }
  }
}

export class InvisibleBlock extends BlockType {
  geometry(): BlockModel {
    return { boxes: [] }
  }
}

export class UnknownBlock extends CubeBlock {}
