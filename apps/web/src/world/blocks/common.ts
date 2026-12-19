// Suggestions for block inputs. Any other block can be typed by hand.

const WOODS = ['oak', 'spruce', 'birch', 'jungle', 'acacia', 'dark_oak', 'mangrove', 'cherry']
const NETHER_WOODS = ['crimson', 'warped']
const COLORS = [
  'white', 'light_gray', 'gray', 'black', 'brown', 'red', 'orange', 'yellow',
  'lime', 'green', 'cyan', 'light_blue', 'blue', 'purple', 'magenta', 'pink',
]
const WITH_SLAB_STAIRS_WALL = [
  'cobblestone', 'mossy_cobblestone', 'stone_brick', 'mossy_stone_brick', 'brick', 'sandstone', 'red_sandstone',
  'granite', 'diorite', 'andesite', 'cobbled_deepslate', 'polished_deepslate', 'deepslate_brick', 'deepslate_tile',
  'blackstone', 'polished_blackstone', 'polished_blackstone_brick', 'nether_brick', 'prismarine', 'mud_brick',
]

const combine = (left: string[], right: string[]) => left.flatMap((l) => right.map((r) => `${l}_${r}`))

export const COMMON_BLOCKS = [
  'air', 'stone', 'smooth_stone', 'cobblestone', 'mossy_cobblestone', 'stone_bricks', 'mossy_stone_bricks',
  'cracked_stone_bricks', 'chiseled_stone_bricks', 'granite', 'diorite', 'andesite', 'polished_granite',
  'polished_diorite', 'polished_andesite', 'deepslate', 'cobbled_deepslate', 'polished_deepslate', 'deepslate_bricks',
  'deepslate_tiles', 'tuff', 'calcite', 'blackstone', 'polished_blackstone', 'polished_blackstone_bricks', 'bricks',
  'mud_bricks', 'packed_mud', 'nether_bricks', 'red_nether_bricks', 'netherrack', 'end_stone', 'end_stone_bricks',
  'sandstone', 'smooth_sandstone', 'cut_sandstone', 'red_sandstone', 'quartz_block', 'smooth_quartz', 'quartz_bricks',
  'quartz_pillar', 'purpur_block', 'prismarine', 'prismarine_bricks', 'dark_prismarine', 'obsidian', 'bedrock',
  'grass_block', 'dirt', 'coarse_dirt', 'podzol', 'dirt_path', 'moss_block', 'gravel', 'sand', 'red_sand', 'clay',
  'snow_block', 'ice', 'packed_ice', 'blue_ice', 'water', 'lava', 'glass', 'glass_pane', 'iron_bars', 'bookshelf',
  'hay_block', 'glowstone', 'sea_lantern', 'shroomlight', 'lantern', 'torch', 'iron_block', 'gold_block',
  'diamond_block', 'emerald_block', 'copper_block', 'short_grass', 'fern', 'vine', 'terracotta',
  'smooth_stone_slab', 'stone_slab', 'stone_stairs', 'quartz_slab', 'quartz_stairs',
  ...combine(WOODS, ['planks', 'log', 'wood', 'leaves']),
  ...combine(NETHER_WOODS, ['planks', 'stem', 'hyphae']),
  ...combine([...WOODS, ...NETHER_WOODS], ['stairs', 'slab', 'fence', 'fence_gate', 'door', 'trapdoor']),
  ...combine(COLORS, ['concrete', 'wool', 'terracotta', 'stained_glass', 'stained_glass_pane', 'carpet']),
  ...combine(WITH_SLAB_STAIRS_WALL, ['slab', 'stairs', 'wall']),
]

/** minecraft: is the default namespace, so it is not shown. */
export const shortName = (name: string) => name.replace(/^minecraft:/, '')
