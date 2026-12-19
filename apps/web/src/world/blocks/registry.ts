import { faces, type BlockType, type FaceTextures, type Vec3 } from './types'
import {
  AttachedBlock, BoxBlock, CrossBlock, CubeBlock, DoorBlock, FacingCubeBlock, FenceBlock, FenceGateBlock,
  FluidBlock, InvisibleBlock, LanternBlock, LayerBlock, PaneBlock, PillarBlock, PottedBlock, SlabBlock,
  SnowBlock, StairsBlock, TallPlantBlock, ThinPillarBlock, TorchBlock, TrapdoorBlock, UnknownBlock, WallBlock,
} from './shapes'

export const UNKNOWN_TEXTURE = 'litematic:unknown'

/** Names that changed between Minecraft versions. */
const ALIASES: Record<string, string> = {
  grass: 'short_grass',
  grass_path: 'dirt_path',
  chain: 'iron_chain',
  sign: 'oak_sign',
  wall_sign: 'oak_wall_sign',
}

const WOODS = 'oak|spruce|birch|jungle|acacia|dark_oak|pale_oak|mangrove|cherry|bamboo|crimson|warped'
const DYES =
  'white|orange|magenta|light_blue|yellow|lime|pink|gray|light_gray|cyan|purple|blue|brown|green|red|black'

/** Texture of the material that stairs, slabs, walls and fences are made of. */
const MATERIALS: Record<string, string> = {
  quartz: 'quartz_block_side',
  smooth_quartz: 'quartz_block_bottom',
  smooth_sandstone: 'sandstone_top',
  smooth_red_sandstone: 'red_sandstone_top',
  purpur: 'purpur_block_side',
  petrified_oak: 'oak_planks',
}

function material(name: string): string {
  if (MATERIALS[name]) return MATERIALS[name]
  if (new RegExp(`^(${WOODS})$`).test(name)) return `${name}_planks`
  return /(brick|tile)$/.test(name) ? `${name}s` : name
}

type Factory = (name: string, match: RegExpMatchArray, tex: (path: string) => string) => BlockType
const rules: [RegExp, Factory][] = []

/** The first matching rule wins, so exceptions go before general patterns. */
function rule(pattern: RegExp, create: Factory) {
  rules.push([new RegExp(`^(?:${pattern.source})$`), create])
}

const boxes = (from: Vec3, to: Vec3): [Vec3, Vec3][] => [[from, to]]
/** Textures of a block with a front side, for facing=north. */
const front = (frontSide: string, side: string, top: string, bottom = top): FaceTextures => ({
  ...faces(side, top, bottom), north: frontSide,
})

rule(/air|cave_air|void_air|barrier|light|structure_void|moving_piston/, (n) => new InvisibleBlock(n, faces(n)))
rule(/water|bubble_column/, (n, _, t) => new FluidBlock(n, faces(t('water_still')), 'translucent'))
rule(/lava/, (n, _, t) => new FluidBlock(n, faces(t('lava_still')), 'solid'))

// Building shapes
rule(/(.+)_stairs/, (n, m, t) => new StairsBlock(n, faces(t(material(m[1]!)))))
rule(/smooth_stone_slab/, (n, _, t) => new SlabBlock(n, faces(t('smooth_stone_slab_side'), t('smooth_stone'))))
rule(/(.+)_slab/, (n, m, t) => new SlabBlock(n, faces(t(material(m[1]!)))))
rule(/(.+)_fence_gate/, (n, m, t) => new FenceGateBlock(n, faces(t(material(m[1]!)))))
rule(/(.+)_fence/, (n, m, t) => new FenceBlock(n, faces(t(material(m[1]!)))))
rule(/(.+)_wall/, (n, m, t) => new WallBlock(n, faces(t(material(m[1]!)))))
rule(/(.+)_trapdoor/, (n, m, t) => new TrapdoorBlock(n, faces(t(m[0]))))
rule(/(.+)_door/, (n, m, t) => new DoorBlock(n, faces(t(`${m[0]}_bottom`)), faces(t(`${m[0]}_top`))))
rule(/(.+)_button/, (n, m, t) => new AttachedBlock(n, faces(t(material(m[1]!))), [6, 4, 2]))
rule(/lever/, (n, _, t) => new AttachedBlock(n, faces(t('cobblestone')), [6, 8, 3]))
rule(/(.+)_pressure_plate/, (n, m, t) => new BoxBlock(n, faces(t(material(m[1]!))), boxes([1, 0, 1], [15, 1, 15])))
rule(/glass_pane/, (n, _, t) => new PaneBlock(n, faces(t('glass')), 'translucent'))
rule(/(.+_stained_glass)_pane/, (n, m, t) => new PaneBlock(n, faces(t(m[1]!)), 'translucent'))
rule(/iron_bars|copper_bars/, (n, m, t) => new PaneBlock(n, faces(t(m[0])), 'cutout'))
rule(/iron_chain|copper_chain/, (n, m, t) => new ThinPillarBlock(n, faces(t(m[0]))))
rule(/ladder/, (n, _, t) => new BoxBlock(n, faces(t('ladder')), boxes([0, 0, 15], [16, 16, 16]), 'cutout'))
rule(/(.+)_wall_(?:hanging_)?sign/, (n, m, t) =>
  new BoxBlock(n, faces(t(material(m[1]!))), boxes([0, 4, 14], [16, 12, 16])))
rule(/(.+?)_(?:hanging_)?sign/, (n, m, t) =>
  new BoxBlock(n, faces(t(material(m[1]!))), [[[0, 9, 7], [16, 16, 9]], [[7, 0, 7], [9, 9, 9]]]))

// Light sources
rule(/(?:(soul|redstone|copper)_)?(?:wall_)?torch/, (n, m, t) =>
  new TorchBlock(n, faces(t(m[1] ? `${m[1]}_torch` : 'torch'))))
rule(/(?:soul_|copper_)?lantern/, (n, m, t) => new LanternBlock(n, faces(t(m[0]))))
rule(/(?:soul_)?campfire/, (n, _, t) => new BoxBlock(n, faces(t('campfire_log')), boxes([0, 0, 0], [16, 7, 16])))
rule(/end_rod/, (n, _, t) => new ThinPillarBlock(n, faces(t('end_rod'))))
rule(/(.+_)?candle/, (n, m, t) => new BoxBlock(n, faces(t(m[0])), boxes([7, 0, 7], [9, 6, 9])))

// Plants
rule(/mangrove_roots/, (n, _, t) =>
  new CubeBlock(n, faces(t('mangrove_roots_side'), t('mangrove_roots_top')), 'cutout'))
rule(/muddy_mangrove_roots/, (n, m, t) => new PillarBlock(n, faces(t(`${m[0]}_side`), t(`${m[0]}_top`))))
rule(/lily_pad/, (n, _, t) => new BoxBlock(n, faces(t('lily_pad')), boxes([0, 0, 0], [16, 1, 16]), 'cutout'))
rule(/frogspawn|leaf_litter|pink_petals|wildflowers/, (n, m, t) =>
  new BoxBlock(n, faces(t(m[0])), boxes([0, 0, 0], [16, 1, 16]), 'cutout'))
rule(/(big|small)_dripleaf/, (n, m, t) =>
  new BoxBlock(n, faces(t(`${m[0]}_top`)), [[[0, 14, 0], [16, 15, 16]], [[7, 0, 9], [9, 14, 11]]], 'cutout'))
rule(/vine|glow_lichen|sculk_vein|resin_clump/, (n, m, t) => new LayerBlock(n, faces(t(m[0]))))
rule(/flower_pot/, (n, _, t) => new BoxBlock(n, faces(t('flower_pot')), boxes([5, 0, 5], [11, 6, 11])))
rule(/potted_(.+)/, (n, m, t) => new PottedBlock(n, faces(t('flower_pot')), t(m[1]!)))
rule(/(tall_grass|large_fern|rose_bush|lilac|peony|sunflower|tall_seagrass|pitcher_plant)/, (n, m, t) =>
  new TallPlantBlock(n, faces('', t(`${m[1]}_top`), t(`${m[1]}_bottom`))))
rule(/(.+)_(?:tulip|orchid|sapling|roots|fungus|coral|coral_fan|bush|sprouts|propagule|stem_crop)|short_grass|fern|dandelion|poppy|allium|azure_bluet|oxeye_daisy|cornflower|lily_of_the_valley|wither_rose|torchflower|torchflower_crop|pitcher_crop|(?:red|brown)_mushroom|cobweb|sugar_cane|kelp|kelp_plant|seagrass|bamboo|cave_vines|cave_vines_plant|(?:weeping|twisting)_vines(?:_plant)?|wheat|carrots|potatoes|beetroots|nether_wart|sweet_berry_bush|bush|firefly_bush|(?:short|tall)_dry_grass|spore_blossom|pointed_dripstone|(?:small|medium|large)_amethyst_bud|amethyst_cluster|melon_stem|pumpkin_stem|fire|soul_fire/,
  (n, m, t) => new CrossBlock(n, faces(t(m[0]))))
rule(/(?:.+_)?leaves/, (n, m, t) => new CubeBlock(n, faces(t(m[0])), 'cutout'))
rule(/(?:flowering_)?azalea/, (n, m, t) =>
  new BoxBlock(n, faces(t(`${m[0]}_side`), t(`${m[0]}_top`)), boxes([0, 5, 0], [16, 16, 16]), 'cutout'))
rule(/cactus/, (n, _, t) =>
  new BoxBlock(n, faces(t('cactus_side'), t('cactus_top')), boxes([1, 0, 1], [15, 16, 15])))

// Flat and small blocks
rule(/moss_carpet|pale_moss_carpet/, (n, m, t) =>
  new BoxBlock(n, faces(t(m[0].replace('carpet', 'block'))), boxes([0, 0, 0], [16, 1, 16])))
rule(/(.+)_carpet/, (n, m, t) => new BoxBlock(n, faces(t(`${m[1]}_wool`)), boxes([0, 0, 0], [16, 1, 16])))
rule(/snow/, (n, _, t) => new SnowBlock(n, faces(t('snow'))))
rule(/(?:(?:powered|detector|activator)_)?rail/, (n, m, t) =>
  new BoxBlock(n, faces(t(m[0])), boxes([0, 0, 0], [16, 1, 16]), 'cutout'))
rule(/redstone_wire/, (n, _, t) =>
  new BoxBlock(n, faces(t('redstone_dust_dot')), boxes([5, 0, 5], [11, 1, 11]), 'cutout'))
rule(/repeater|comparator/, (n, m, t) =>
  new BoxBlock(n, faces(t('smooth_stone'), t(m[0])), boxes([0, 0, 0], [16, 2, 16])))
rule(/(.+)_bed/, (n, m, t) => new BoxBlock(n, faces(t(`${m[1]}_wool`)), boxes([0, 3, 0], [16, 9, 16])))
rule(/(?:trapped_|copper_)?chest/, (n, _, t) => new BoxBlock(n, faces(t('oak_planks')), boxes([1, 0, 1], [15, 14, 15])))
rule(/ender_chest/, (n, _, t) => new BoxBlock(n, faces(t('obsidian')), boxes([1, 0, 1], [15, 14, 15])))
rule(/(.+)_wall_(?:head|skull)/, (n, m, t) =>
  new BoxBlock(n, faces(t(`${m[1]}_head`)), boxes([4, 4, 8], [12, 12, 16])))
rule(/(.+)_(?:head|skull)/, (n, m, t) => (m[0] === 'piston_head'
  ? new BoxBlock(n, faces(t('piston_top')), [[[0, 12, 0], [16, 16, 16]], [[6, 0, 6], [10, 12, 10]]])
  : new BoxBlock(n, faces(t(`${m[1]}_head`)), boxes([4, 0, 4], [12, 8, 12]))))
rule(/stonecutter/, (n, _, t) =>
  new BoxBlock(n, faces(t('stonecutter_side'), t('stonecutter_top'), t('stonecutter_bottom')), boxes([0, 0, 0], [16, 9, 16])))
rule(/enchanting_table/, (n, _, t) =>
  new BoxBlock(n, faces(t('enchanting_table_side'), t('enchanting_table_top'), t('enchanting_table_bottom')), boxes([0, 0, 0], [16, 12, 16])))
rule(/daylight_detector/, (n, _, t) =>
  new BoxBlock(n, faces(t('daylight_detector_side'), t('daylight_detector_top')), boxes([0, 0, 0], [16, 6, 16])))
rule(/lectern/, (n, _, t) =>
  new BoxBlock(n, faces(t('lectern_sides'), t('lectern_top'), t('oak_planks')), [
    [[0, 0, 0], [16, 2, 16]], [[4, 2, 4], [12, 13, 12]], [[0, 13, 1], [16, 16, 15]],
  ]))
rule(/(?:(?:water|lava|powder_snow)_)?cauldron/, (n, _, t) =>
  new BoxBlock(n, faces(t('cauldron_side'), t('cauldron_top'), t('cauldron_bottom')), boxes([0, 3, 0], [16, 16, 16])))
rule(/(?:chipped_|damaged_)?anvil/, (n, m, t) =>
  new BoxBlock(n, faces(t('anvil'), t(`${m[0]}_top`)), [[[2, 0, 2], [14, 4, 14]], [[6, 4, 5], [10, 10, 11]], [[3, 10, 0], [13, 16, 16]]]))
rule(/hopper/, (n, _, t) =>
  new BoxBlock(n, faces(t('hopper_outside'), t('hopper_top')), [[[0, 10, 0], [16, 16, 16]], [[4, 4, 4], [12, 10, 12]], [[6, 0, 6], [10, 4, 10]]]))
rule(/lightning_rod/, (n, _, t) => new ThinPillarBlock(n, faces(t('lightning_rod'))))
rule(/dirt_path|farmland/, (n, m, t) =>
  new BoxBlock(n, faces(t(m[0] === 'farmland' ? 'dirt' : 'dirt_path_side'), t(m[0] === 'farmland' ? m[0] : 'dirt_path_top'), t('dirt')), boxes([0, 0, 0], [16, 15, 16])))

// Logs and pillars
rule(/((?:stripped_)?.+)_(log|stem)/, (n, m, t) => (m[0] === 'mushroom_stem'
  ? new CubeBlock(n, faces(t(m[0])))
  : new PillarBlock(n, faces(t(m[0]), t(`${m[0]}_top`)))))
rule(/((?:stripped_)?.+)_(wood|hyphae)/, (n, m, t) =>
  new PillarBlock(n, faces(t(`${m[1]}_${m[2] === 'wood' ? 'log' : 'stem'}`))))
rule(/(?:stripped_)?bamboo_block/, (n, m, t) => new PillarBlock(n, faces(t(m[0]), t(`${m[0]}_top`))))
rule(/hay_block|bone_block|basalt|polished_basalt|purpur_pillar|quartz_pillar/, (n, m, t) =>
  new PillarBlock(n, faces(t(m[0].endsWith('pillar') ? m[0] : `${m[0]}_side`), t(`${m[0]}_top`))))
rule(/deepslate|infested_deepslate/, (n, _, t) => new PillarBlock(n, faces(t('deepslate'), t('deepslate_top'))))

// Cubes with different sides
rule(/grass_block|podzol|mycelium/, (n, m, t) =>
  new CubeBlock(n, faces(t(`${m[0]}_side`), t(`${m[0]}_top`), t('dirt'))))
rule(/furnace|blast_furnace|smoker/, (n, m, t) =>
  new FacingCubeBlock(n, front(t(`${m[0]}_front`), t(`${m[0]}_side`), t(`${m[0]}_top`))))
rule(/dispenser|dropper/, (n, m, t) => new FacingCubeBlock(n, front(t(`${m[0]}_front`), t('furnace_side'), t('furnace_top'))))
rule(/observer/, (n, _, t) => new FacingCubeBlock(n, front(t('observer_front'), t('observer_side'), t('observer_top'))))
rule(/carved_pumpkin|jack_o_lantern/, (n, m, t) => new FacingCubeBlock(n, front(t(m[0]), t('pumpkin_side'), t('pumpkin_top'))))
rule(/barrel/, (n, _, t) =>
  new FacingCubeBlock(n, { ...front(t('barrel_top'), t('barrel_side'), t('barrel_side')), south: t('barrel_bottom') }))
rule(/(?:sticky_)?piston/, (n, m, t) =>
  new FacingCubeBlock(n, { ...front(t(m[0] === 'piston' ? 'piston_top' : 'piston_top_sticky'), t('piston_side'), t('piston_side')), south: t('piston_bottom') }))
rule(/bookshelf|chiseled_bookshelf/, (n, m, t) =>
  new CubeBlock(n, faces(t(m[0] === 'bookshelf' ? m[0] : 'chiseled_bookshelf_empty'), t(m[0] === 'bookshelf' ? 'oak_planks' : 'chiseled_bookshelf_top'))))
rule(/crafting_table/, (n, _, t) =>
  new CubeBlock(n, faces(t('crafting_table_side'), t('crafting_table_top'), t('oak_planks'))))
rule(/(cartography|fletching|smithing)_table/, (n, m, t) =>
  new CubeBlock(n, faces(t(`${m[0]}_side${m[1] === 'cartography' ? '1' : ''}`), t(`${m[0]}_top`))))
rule(/loom|composter|tnt/, (n, m, t) => new CubeBlock(n, faces(t(`${m[0]}_side`), t(`${m[0]}_top`), t(`${m[0]}_bottom`))))
rule(/(?:red_)?sandstone/, (n, m, t) => new CubeBlock(n, faces(t(m[0]), t(`${m[0]}_top`), t(`${m[0]}_bottom`))))
rule(/(?:cut|chiseled)_((?:red_)?sandstone)/, (n, m, t) => new CubeBlock(n, faces(t(m[0]), t(`${m[1]}_top`))))
rule(/smooth_(quartz|sandstone|red_sandstone)/, (n, m, t) => new CubeBlock(n, faces(t(material(m[0])))))
rule(/quartz_block/, (n, _, t) => new CubeBlock(n, faces(t('quartz_block_side'), t('quartz_block_top'))))
rule(/jukebox/, (n, _, t) => new CubeBlock(n, faces(t('jukebox_side'), t('jukebox_top'))))
rule(/melon|pumpkin|ancient_debris|target|bee_nest|beehive|lodestone|respawn_anchor/, (n, m, t) =>
  new CubeBlock(n, faces(t(`${m[0]}_side`), t(`${m[0]}_top`))))
rule(/magma_block/, (n, _, t) => new CubeBlock(n, faces(t('magma'))))
rule(/snow_block/, (n, _, t) => new CubeBlock(n, faces(t('snow'))))
rule(/suspicious_(gravel|sand)/, (n, m, t) => new CubeBlock(n, faces(t(`${m[0]}_0`))))
rule(/(?:.+_)?shulker_box/, (n, m, t) => new CubeBlock(n, faces(t(m[0]))))

// Transparent cubes
rule(new RegExp(`(?:(?:${DYES})_stained_)?glass|tinted_glass|ice|frosted_ice|slime_block|honey_block`), (n, m, t) =>
  new CubeBlock(n, faces(t(m[0] === 'honey_block' ? 'honey_block_side' : m[0])), 'translucent'))
rule(/spawner|trial_spawner|vault|copper_grate|.+_copper_grate|scaffolding|beacon/, (n, m, t) =>
  new CubeBlock(n, faces(t(m[0])), 'cutout'))

// Plain cubes: the texture has the same name as the block
rule(/.+_(?:planks|bricks|tiles|concrete|concrete_powder|terracotta|wool|ore|block|mosaic|nylium|sand|ice|froglight|bulb|deepslate|granite|diorite|andesite|blackstone|tuff|copper|cinnabar|sulfur)|stone|granite|diorite|andesite|tuff|calcite|cobblestone|mossy_cobblestone|smooth_stone|chiseled_.+|end_stone|blackstone|dripstone_block|dirt|coarse_dirt|rooted_dirt|mud|packed_mud|clay|gravel|sand|bricks|terracotta|prismarine|dark_prismarine|netherrack|soul_sand|soul_soil|glowstone|sea_lantern|shroomlight|obsidian|crying_obsidian|bedrock|redstone_lamp|note_block|sponge|wet_sponge|sculk|moss_block|creaking_heart|cinnabar|sulfur/,
  (n, m, t) => new CubeBlock(n, faces(t(m[0]))))

const cache = new Map<string, BlockType>()

/** One instance per block name. Unknown blocks get a visible placeholder and one warning. */
export function blockType(name: string): BlockType {
  let type = cache.get(name)
  if (!type) {
    type = create(name)
    cache.set(name, type)
  }
  return type
}

// Waxed and infested blocks look exactly like the plain ones.
const lookOf = (path: string) => (ALIASES[path] ?? path).replace(/^(waxed|infested)_/, '')

/** Accepts what a user types: the namespace is optional, a state is ignored. Only catches typos. */
export function isKnownBlock(text: string): boolean {
  const path = lookOf(text.trim().replace(/\[.*/, '').replace(/^minecraft:/, ''))
  return rules.some(([pattern]) => pattern.test(path))
}

function create(name: string): BlockType {
  const [namespace, fullPath] = name.split(':') as [string, string]
  const path = lookOf(fullPath)
  for (const [pattern, factory] of rules) {
    const match = path.match(pattern)
    if (match) return factory(name, match, (texture) => `${namespace}:${texture}`)
  }
  console.warn(`Unknown block ${name}, drawing a placeholder`)
  return new UnknownBlock(name, faces(UNKNOWN_TEXTURE))
}
