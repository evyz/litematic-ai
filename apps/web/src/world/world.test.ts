import { readFileSync } from 'node:fs'
import { describe, expect, test, vi } from 'vitest'
import { COMMON_BLOCKS } from './blocks/common'
import { blockType, isKnownBlock } from './blocks/registry'
import { UnknownBlock } from './blocks/shapes'
import { parseState, type Box } from './blocks/types'
import { blockIndex, fogRange, overview, parseChunkFrame, shouldKeep, type Chunk } from './chunks'
import { compilePalette, DIRECTIONS, type Quad } from './mesher/compile'
import { meshSection, type MeshData } from './mesher/mesh'
import { LoadedChunks, parsePublishedWorld } from './published'
import { raycast } from './raycast'

const boxesOf = (key: string): Box[] => {
  const state = parseState(`minecraft:${key}`)
  return blockType(state.name).geometry(state).boxes
}
const isFilled = (boxes: Box[], point: number[]) =>
  boxes.some((b) => point.every((v, i) => v > b.from[i]! && v < b.to[i]!))

/** Which quarters of the half that has the step are filled: nw, ne, sw, se. */
const quarters = (key: string, y: number) => {
  const boxes = boxesOf(key)
  const points = { nw: [4, y, 4], ne: [12, y, 4], sw: [4, y, 12], se: [12, y, 12] }
  return Object.entries(points).filter(([, p]) => isFilled(boxes, p)).map(([name]) => name).join(' ')
}

test('chunk frame: same fixture as in Go', () => {
  const file = readFileSync(new URL('../../../../contracts/chunk-frame.bin', import.meta.url))
  const { pos, data } = parseChunkFrame(new Uint8Array(file).buffer)
  expect(pos).toEqual({ cx: -1, cy: 2, cz: -300 })
  expect(data).toEqual(Uint16Array.from({ length: 4096 }, (_, i) => i * 7919))
})

test('published world: a header of any length and chunk frames', () => {
  const frame = readFileSync(new URL('../../../../contracts/chunk-frame.bin', import.meta.url))
  for (const name of ['a', 'ab', 'é']) {
    const header = { palette: ['minecraft:air', name], columns: [{ cx: -1, cz: -300, minCy: 2, maxCy: 2 }] }
    const json = new TextEncoder().encode(JSON.stringify(header))
    const file = new Uint8Array(4 + json.length + frame.length * 2)
    new DataView(file.buffer).setUint32(0, json.length, true)
    file.set(json, 4)
    file.set(frame, 4 + json.length)
    file.set(frame, 4 + json.length + frame.length)
    const { chunks, ...rest } = parsePublishedWorld(file.buffer)
    expect(rest).toEqual(header)
    expect(chunks.map((c) => c.pos)).toEqual([{ cx: -1, cy: 2, cz: -300 }, { cx: -1, cy: 2, cz: -300 }])
    expect(chunks[1]!.data).toEqual(Uint16Array.from({ length: 4096 }, (_, i) => i * 7919))
  }
})

test('loaded chunks: near ones first, each once until the camera has left it', () => {
  const chunks: Chunk[] = [3, 0, 1, 2].map((cx) => ({ pos: { cx, cy: 0, cz: 0 }, data: new Uint16Array(4096) }))
  let seen: number[] = []
  const loaded = new LoadedChunks(chunks, ({ pos }) => seen.push(pos.cx))
  const move = (cx: number, radius: number) => {
    seen = []
    loaded.moveTo({ cx, cz: 0, radius })
    return seen
  }
  expect(move(0, 1)).toEqual([0, 1])
  expect(move(1, 1)).toEqual([2])
  expect(move(2, 1)).toEqual([3])
  expect(move(3, 1)).toEqual([]) // 1 is kept, 0 is not
  expect(move(1, 1)).toEqual([0])
  expect(move(1, 2)).toEqual([])
})

test('overview: looks at the middle of the build', () => {
  expect(overview([], 4)).toBeNull()
  const wide = Array.from({ length: 40 * 40 }, (_, i) => ({ cx: i % 40, cz: Math.floor(i / 40), minCy: 0, maxCy: 3 }))
  for (const columns of [[{ cx: -1, cz: 2, minCy: 0, maxCy: 1 }], wide]) {
    const { position: [x, y, z], yaw, pitch } = overview(columns, 4)!
    const [cx, cy, cz] = columns === wide ? [320, 32, 320] : [-8, 16, 40]
    const distance = Math.hypot(x - cx!, z - cz!)
    expect(distance).toBeLessThan(4 * 16)
    // Forward is where the camera looks with this yaw and pitch.
    expect(x - Math.sin(yaw) * distance).toBeCloseTo(cx!)
    expect(z - Math.cos(yaw) * distance).toBeCloseTo(cz!)
    expect(y + Math.tan(pitch) * distance).toBeCloseTo(cy!)
  }
  expect(overview(wide, 4)!.position[1]).toBeGreaterThan(64) // not inside the walls
})

describe('stairs', () => {
  const high = { north: 'nw ne', east: 'ne se', south: 'sw se', west: 'nw sw' }
  for (const [facing, expected] of Object.entries(high)) {
    test(`straight, facing ${facing}`, () => {
      const bottom = `oak_stairs[facing=${facing},half=bottom,shape=straight]`
      const top = `oak_stairs[facing=${facing},half=top,shape=straight]`
      expect(quarters(bottom, 12)).toBe(expected)
      expect(quarters(bottom, 4)).toBe('nw ne sw se')
      // Upside down, but still facing the same way.
      expect(quarters(top, 4)).toBe(expected)
      expect(quarters(top, 12)).toBe('nw ne sw se')
    })
  }

  test.each([
    ['east', 'outer_right', 'se'], ['east', 'outer_left', 'ne'],
    ['east', 'inner_right', 'ne sw se'], ['east', 'inner_left', 'nw ne se'],
    ['north', 'outer_right', 'ne'], ['north', 'outer_left', 'nw'],
    ['south', 'inner_right', 'nw sw se'], ['west', 'inner_left', 'nw sw se'],
  ])('corner, facing %s, %s', (facing, shape, expected) => {
    expect(quarters(`oak_stairs[facing=${facing},half=bottom,shape=${shape}]`, 12)).toBe(expected)
    expect(quarters(`oak_stairs[facing=${facing},half=top,shape=${shape}]`, 4)).toBe(expected)
  })
})

test('slabs', () => {
  const range = (type: string) => boxesOf(`stone_slab[type=${type}]`).map((b) => [b.from[1], b.to[1]])
  expect(range('bottom')).toEqual([[0, 8]])
  expect(range('top')).toEqual([[8, 16]])
  expect(range('double')).toEqual([[0, 16]])
  const state = parseState('minecraft:stone_slab[type=double]')
  expect(blockType(state.name).isOpaqueFullCube(state)).toBe(true)
})

test('logs show their ends along the axis', () => {
  const ends = (axis: string) =>
    Object.entries(boxesOf(`oak_log[axis=${axis}]`)[0]!.textures)
      .filter(([, texture]) => texture.endsWith('_top')).map(([face]) => face).sort()
  expect(ends('x')).toEqual(['east', 'west'])
  expect(ends('y')).toEqual(['down', 'up'])
  expect(ends('z')).toEqual(['north', 'south'])
})

test('wall torch stands at the wall behind it', () => {
  expect(boxesOf('wall_torch[facing=north]')[0]!.from[2]).toBeGreaterThan(8)
  expect(boxesOf('wall_torch[facing=east]')[0]!.to[0]).toBeLessThan(8)
  expect(blockType('minecraft:soul_torch').constructor).toBe(blockType('minecraft:torch').constructor)
})

// All block names from the files in mocks/.
const SAMPLE_BLOCKS = `acacia_leaves acacia_slab acacia_wood allium andesite andesite_slab andesite_stairs andesite_wall
azalea azalea_leaves azure_bluet barrel big_dripleaf birch_planks birch_stairs birch_wood black_concrete
black_stained_glass black_terracotta black_wool blast_furnace blue_stained_glass blue_stained_glass_pane blue_terracotta
blue_wool bookshelf brick_slab brick_stairs brick_wall bricks brown_candle brown_concrete brown_mushroom brown_terracotta
calcite campfire cave_vines chiseled_red_sandstone cobbled_deepslate cobbled_deepslate_slab cobblestone cobblestone_slab
cobblestone_stairs cobblestone_wall composter cornflower cracked_deepslate_bricks cracked_deepslate_tiles
cracked_stone_bricks crafting_table crimson_roots dandelion dark_prismarine daylight_detector dead_bush
deepslate_brick_slab deepslate_bricks deepslate_tile_slab diorite diorite_stairs diorite_wall dirt flower_pot
flowering_azalea_leaves frogspawn furnace glass glow_lichen granite granite_slab granite_stairs granite_wall grass
grass_block gray_concrete gray_stained_glass_pane gray_terracotta green_terracotta hanging_roots hay_block iron_chain
jukebox jungle_door jungle_leaves jungle_log ladder lantern large_fern lectern lever light_blue_concrete
light_blue_stained_glass light_gray_stained_glass_pane lily_pad lime_terracotta magenta_concrete mangrove_roots
mangrove_wood moss_block mossy_cobblestone mossy_cobblestone_slab mossy_cobblestone_stairs mossy_cobblestone_wall
mossy_stone_brick_slab mossy_stone_brick_stairs mossy_stone_bricks mud_brick_wall mud_bricks mushroom_stem nether_bricks
oak_fence oak_leaves oak_log oak_planks oak_slab oak_stairs oak_trapdoor oak_wood obsidian orange_concrete
orange_terracotta oxeye_daisy packed_ice packed_mud pale_oak_trapdoor pink_carpet pink_stained_glass_pane pink_tulip
pink_wool piston_head pitcher_crop player_head polished_andesite polished_blackstone_button polished_diorite_slab
polished_diorite_stairs polished_granite polished_granite_stairs poppy potted_allium potted_azure_bluet
potted_blue_orchid potted_oxeye_daisy potted_pink_tulip potted_red_mushroom potted_torchflower prismarine
prismarine_bricks purple_wool quartz_block quartz_slab quartz_stairs red_concrete red_nether_bricks red_sandstone
red_terracotta redstone_lamp rose_bush short_grass skeleton_skull small_dripleaf smoker smooth_quartz smooth_quartz_slab
smooth_quartz_stairs smooth_red_sandstone soul_campfire soul_lantern spruce_button spruce_fence spruce_fence_gate
spruce_log spruce_planks spruce_slab spruce_stairs spruce_trapdoor spruce_wall_sign spruce_wood stone stone_brick_slab
stone_brick_stairs stone_brick_wall stone_bricks stone_button stone_stairs stonecutter stripped_dark_oak_wood
stripped_oak_log stripped_spruce_log stripped_spruce_wood suspicious_gravel tall_grass terracotta trapped_chest
water_cauldron white_bed white_carpet white_concrete white_concrete_powder white_stained_glass_pane white_terracotta
white_tulip water lava torch wall_torch redstone_wall_torch snow vine muddy_mangrove_roots`.split(/\s+/)

test('every block of the samples has a type', () => {
  expect(SAMPLE_BLOCKS.filter((name) => blockType(`minecraft:${name}`) instanceof UnknownBlock)).toEqual([])
})

test('an unknown block gets a placeholder and one warning', () => {
  const warn = vi.spyOn(console, 'warn').mockImplementation(() => {})
  const { blocks } = compilePalette(['minecraft:air', 'mod:machine', 'mod:machine[on=true]'])
  expect(blocks.map((b) => b.quads.length)).toEqual([0, 6, 6])
  expect(warn).toHaveBeenCalledOnce()
})

test('quads look outside and stay within the texture', () => {
  const states = ['', '[facing=east]', '[facing=south,half=top,open=true]', '[axis=x]', '[axis=z]',
    '[east=true,north=true,up=true]', '[east=tall,north=low,up=true]', '[facing=west,face=ceiling,hanging=true]']
  const palette = SAMPLE_BLOCKS.flatMap((name) => states.map((state) => `minecraft:${name}${state}`))
  const { blocks, textures } = compilePalette(palette)
  blocks.forEach((block, i) => {
    for (const { corners: c, uv, layer, neighbour } of block.quads) {
      expect(textures[layer], palette[i]).toBeDefined()
      expect(uv.every((v) => v >= 0 && v <= 16), palette[i]).toBe(true)
      if (neighbour < 0) continue
      const a = [0, 1, 2].map((k) => c[3 + k]! - c[k]!)
      const b = [0, 1, 2].map((k) => c[6 + k]! - c[k]!)
      const normal = [a[1]! * b[2]! - a[2]! * b[1]!, a[2]! * b[0]! - a[0]! * b[2]!, a[0]! * b[1]! - a[1]! * b[0]!]
      const { offset } = DIRECTIONS[neighbour]!
      expect(normal.reduce((sum, v, k) => sum + v * offset[k]!, 0), palette[i]).toBeGreaterThan(0)
    }
  })
})

describe('section mesh', () => {
  const { blocks } = compilePalette(['minecraft:air', 'minecraft:stone', 'minecraft:glass', 'minecraft:oak_slab[type=bottom]'])
  const section = (...items: [number, number, number, number][]) => {
    const data = new Uint16Array(4096)
    for (const [x, y, z, id] of items) data[blockIndex(x, y, z)] = id
    return data
  }
  const none = DIRECTIONS.map(() => undefined)
  const count = (mesh: { index: Uint32Array } | null) => (mesh ? mesh.index.length / 6 : 0)

  test('hides faces between solid blocks', () => {
    expect(count(meshSection(section([0, 0, 0, 1]), none, blocks).solid)).toBe(6)
    // Two blocks look like one long block.
    expect(count(meshSection(section([0, 0, 0, 1], [1, 0, 0, 1]), none, blocks).solid)).toBe(6)
    // The slab loses its bottom, the stone keeps the face that the slab covers.
    expect(count(meshSection(section([0, 0, 0, 1], [0, 1, 0, 3]), none, blocks).solid)).toBe(11)
  })
  test('glass does not hide stone and joins with glass', () => {
    const mesh = meshSection(section([0, 0, 0, 1], [1, 0, 0, 2], [2, 0, 0, 2]), none, blocks)
    expect(count(mesh.solid)).toBe(6)
    expect(count(mesh.translucent)).toBe(5)
  })
  test('looks into neighbour sections', () => {
    const neighbours = DIRECTIONS.map(({ face }) => (face === 'west' ? section([15, 3, 4, 1]) : undefined))
    expect(count(meshSection(section([0, 3, 4, 1]), neighbours, blocks).solid)).toBe(5)
  })
  test('handles a full section', () => {
    expect(count(meshSection(new Uint16Array(4096).fill(1), none, blocks).solid)).toBe(6)
  })
})

test('merged faces show the same as one face for each block', () => {
  const palette = ['air', 'stone', 'oak_log[axis=x]', 'oak_log[axis=z]', 'grass_block', 'glass', 'water', 'oak_leaves',
    'oak_slab[type=bottom]', 'oak_slab[type=top]', 'oak_stairs[facing=east,half=top,shape=straight]', 'poppy']
  const { blocks } = compilePalette(palette.map((name) => `minecraft:${name}`))
  const alone = (quads: Quad[]) => quads.map((quad) => ({ ...quad, merge: 0 }))
  const notMerged = blocks.map((b) => ({ ...b, quads: alone(b.quads), covered: b.covered && alone(b.covered) }))

  /** Cuts big faces back into blocks. Corners stay in order, so turned and mirrored textures are noticed. */
  const cut = (mesh: MeshData | null) => {
    const faces: string[] = []
    for (let q = 0; mesh && q < mesh.position.length; q += 16) {
      const corner = (i: number) => [...mesh.position.slice(q + i * 4, q + i * 4 + 3), ...mesh.tex.slice(q + i * 4, q + i * 4 + 2)]
      const [first, second, , last] = [corner(0), corner(1), corner(2), corner(3)] as [number[], number[], number[], number[]]
      const blocksIn = (end: number[]) => Math.max(1, ...[0, 1, 2].map((k) => Math.abs(end[k]! - first[k]!) / 16)) | 0
      const width = blocksIn(second), height = blocksIn(last)
      for (let w = 0; w < width; w++) for (let h = 0; h < height; h++) {
        const points = [[w, h], [w + 1, h], [w + 1, h + 1], [w, h + 1]].map(([i, j]) =>
          first.map((v, k) => v + ((second[k]! - v) * i!) / width + ((last[k]! - v) * j!) / height))
        // The texture repeats every 16.
        const start = [3, 4].map((k) => Math.floor(Math.min(...points.map((p) => p[k]!)) / 16) * 16)
        faces.push([...points.flatMap((p) => [p[0], p[1], p[2], p[3]! - start[0]!, p[4]! - start[1]!]), mesh.tex[q + 2], mesh.tex[q + 3]].join())
      }
    }
    return faces.sort()
  }

  let seed = 1
  const random = (max: number) => (seed = (seed * 48271) % 2147483647) % max
  const none = DIRECTIONS.map(() => undefined)
  for (let i = 0; i < 20; i++) {
    // Boxes of one block, one over another, give faces of every size.
    const data = new Uint16Array(4096)
    for (let n = 0; n < 30; n++) {
      const from = [random(16), random(16), random(16)], size = [random(9), random(9), random(9)], id = random(palette.length)
      for (let x = from[0]!; x < Math.min(16, from[0]! + size[0]!); x++)
        for (let y = from[1]!; y < Math.min(16, from[1]! + size[1]!); y++)
          for (let z = from[2]!; z < Math.min(16, from[2]! + size[2]!); z++) data[blockIndex(x, y, z)] = id
    }
    const merged = meshSection(data, none, blocks), plain = meshSection(data, none, notMerged)
    expect(merged.solid!.index.length).toBeLessThan(plain.solid!.index.length)
    expect(cut(merged.solid)).toEqual(cut(plain.solid))
    expect(cut(merged.translucent)).toEqual(cut(plain.translucent))
  }
})

test('raycast', () => {
  const only = (...block: number[]) => (...p: number[]) => p.join() === block.join()
  expect(raycast([0.5, 0.5, 0.5], [1, 0, 0], 10, only(5, 0, 0))).toEqual({ block: [5, 0, 0], before: [4, 0, 0] })
  expect(raycast([0.5, 0.5, 0.5], [-1, 0, 0], 10, only(-3, 0, 0))).toEqual({ block: [-3, 0, 0], before: [-2, 0, 0] })
  expect(raycast([0.5, 0.5, 0.5], [1, 0, 0], 3, only(5, 0, 0))).toBeNull()
  const s = Math.sqrt(1 / 3)
  expect(raycast([0.4, 0.5, 0.6], [s, -s, s], 20, only(4, -4, 4))?.block).toEqual([4, -4, 4])
  expect(raycast([0.5, 0.5, 0.5], [1, 0, 0], 3, only(0, 0, 0))).toEqual({ block: [0, 0, 0], before: null })
})

test('the model may use only blocks that the viewer knows', () => {
  const schema = JSON.parse(readFileSync(new URL('../../../../contracts/plan.schema.json', import.meta.url), 'utf8'))
  const { block, material, stairs, doorBlock } = schema.$defs
  // Houses and fountains also have blocks that the model does not choose.
  const names: string[] = [block, material, stairs, doorBlock].flatMap((list) => list.enum).concat('ladder')
  expect(names.length).toBeGreaterThan(100)
  expect(names.filter((name) => !isKnownBlock(name))).toEqual([])
})

test('a longer palette keeps texture layers of the old one', () => {
  const old = ['minecraft:air', 'minecraft:oak_log[axis=x]', 'minecraft:grass_block']
  const before = compilePalette(old).textures
  const after = compilePalette([...old, 'minecraft:stone', 'minecraft:oak_planks', 'minecraft:dirt']).textures
  expect(after.length).toBeGreaterThan(before.length)
  expect(after.slice(0, before.length)).toEqual(before)
})

test('every suggested block is known', () => {
  expect(COMMON_BLOCKS.filter((name) => !isKnownBlock(name))).toEqual([])
  expect(new Set(COMMON_BLOCKS).size).toBe(COMMON_BLOCKS.length)
  expect(isKnownBlock('minecraft:oak_log[axis=x]')).toBe(true)
  expect(isKnownBlock('grss_blok')).toBe(false)
})

test('fog hides everything before the nearest edge of the loaded chunks', () => {
  for (let radius = 1; radius <= 8; radius++) {
    const [start, end] = fogRange({ fog: true, radius })!
    expect(start).toBeLessThan(end)
    // The camera is at the very end of chunk 0, the last loaded chunk is number radius.
    expect(end).toBeLessThanOrEqual((radius + 1) * 16 - 16)
  }
  expect(fogRange({ fog: false, radius: 4 })).toBeNull()
  expect(fogRange({ fog: true, radius: 0 })).toBeNull()
})

test('columns are kept one chunk further than the radius', () => {
  expect(shouldKeep({ cx: 1, cz: -1 }, { cx: 0, cz: 0 }, 0)).toBe(true)
  expect(shouldKeep({ cx: 2, cz: 0 }, { cx: 0, cz: 0 }, 0)).toBe(false)
})
