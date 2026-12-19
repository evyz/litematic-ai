import { UNKNOWN_TEXTURE } from '../blocks/registry'
import type { TextureRequest } from '../mesher/compile'

// Generated 16x16 textures, used until a texture pack provides a real one.

const DYES: Record<string, string> = {
  light_blue: '#3ab3da', light_gray: '#9d9d97', white: '#e9ecec', orange: '#f07613', magenta: '#bd44b3',
  yellow: '#f8c527', lime: '#70b919', pink: '#ed8dac', gray: '#3e4447', cyan: '#158991', purple: '#792aac',
  blue: '#35399d', brown: '#724728', green: '#546d1b', red: '#a12722', black: '#1b1b20',
}

/** The first match wins, so exceptions go before general patterns. */
const COLORS: [RegExp, string][] = [
  [/grass_block_side|dirt_path_side/, '#7d6a3f'],
  [/leaves|vine|lichen|lily_pad|fern|grass|moss_|azalea|cactus|dripleaf/, '#5f9137'],
  [/(log|stem)_top/, '#b08d57'],
  [/stripped_dark_oak/, '#60492f'], [/stripped_spruce/, '#745a36'], [/stripped_birch/, '#c4b077'],
  [/stripped_.*oak/, '#b19056'], [/stripped/, '#a9825a'],
  [/dark_oak_log/, '#3c2e1a'], [/pale_oak_log/, '#57504c'], [/oak_log/, '#6d5533'], [/spruce_log/, '#3a2510'],
  [/birch_log/, '#d8d7d2'], [/jungle_log/, '#554419'], [/acacia_log/, '#67615a'],
  [/mangrove_log|mangrove_roots/, '#54432a'], [/cherry_log/, '#36212c'],
  [/dark_oak/, '#432b14'], [/pale_oak/, '#e3d9d8'],
  [/oak|crafting|lectern|composter|barrel|bookshelf|ladder/, '#a2834f'],
  [/spruce|campfire|jukebox/, '#735531'], [/birch/, '#c0af79'], [/jungle/, '#a07351'], [/acacia/, '#a85a32'],
  [/mangrove/, '#753630'], [/cherry/, '#e2b3ac'], [/bamboo/, '#c1ad50'], [/crimson/, '#653147'], [/warped/, '#2b6963'],
  [/hay/, '#a68b0c'],
  [/mud_brick|packed_mud/, '#8a6850'], [/mud/, '#3c3a3d'], [/dirt|farmland|podzol|mycelium|rooted/, '#866043'],
  [/red_sand/, '#b8641f'], [/sand|end_stone/, '#dacfa3'], [/gravel/, '#837f7e'],
  [/quartz|calcite|bone|snow/, '#ebe5de'], [/ice/, '#8db4fa'],
  [/water/, '#3f76e4'], [/lava|magma|fire/, '#d45a12'],
  [/mossy/, '#6e765e'], [/granite/, '#956755'], [/diorite/, '#bdbcbd'], [/andesite/, '#888889'],
  [/deepslate/, '#4d4d50'], [/blackstone|basalt|anvil|cauldron|hopper/, '#37333a'], [/obsidian/, '#110b1c'],
  [/red_nether/, '#460709'], [/nether_brick|netherrack/, '#4a1c20'],
  [/dark_prismarine/, '#345c4b'], [/prismarine|sea_lantern/, '#63a598'], [/purpur|chorus|amethyst/, '#a97ea9'],
  [/copper/, '#c06c50'], [/iron/, '#d8d8d8'], [/gold|glowstone|shroomlight|honey|froglight/, '#f0c25a'],
  [/diamond/, '#62ede4'], [/emerald/, '#2acb58'], [/lapis/, '#1f438c'],
  [/redstone_lamp/, '#c98a4e'], [/redstone/, '#ab1f09'],
  [/soul_lantern|soul_torch/, '#5fd3d8'], [/lantern|torch|candle/, '#e8a33d'], [/soul/, '#513f33'],
  [/flower_pot|terracotta/, '#985e44'], [/stone_brick/, '#7a7a7a'], [/cobblestone/, '#7f7f7f'],
  [/brick/, '#976253'], [/stone|furnace|smoker|piston|dispenser|dropper|observer/, '#7e7e7e'],
  [/glass/, '#cfe8ee'], [/head|skull/, '#bcbcbc'],
]

const FLOWERS: [RegExp, string][] = [
  [/dandelion|sunflower|torchflower/, '#f8c527'], [/poppy|rose|red_|crimson/, '#d02b27'], [/allium|lilac/, '#b878ed'],
  [/blue_orchid/, '#2cb0e8'], [/cornflower/, '#466aeb'], [/orange/, '#f07613'], [/pink|peony/, '#ed8dac'],
  [/azure|oxeye|white|lily/, '#f0f0f0'], [/brown_/, '#997450'],
]

function baseColor(texture: string): [number, number, number] {
  const dye = Object.keys(DYES).find((name) => texture.startsWith(`${name}_`))
  const isDyed = dye && /wool|concrete|terracotta|stained|shulker|candle/.test(texture)
  const hex = isDyed ? DYES[dye]! : COLORS.find(([pattern]) => pattern.test(texture))?.[1] ?? colorFromName(texture)
  return toRgb(hex)
}

function toRgb(hex: string): [number, number, number] {
  const n = parseInt(hex.slice(1), 16)
  return [n >> 16, (n >> 8) & 255, n & 255]
}

/** A stable muted color, so that blocks without a rule still differ from each other. */
function colorFromName(name: string): string {
  const h = hash(name)
  const part = (shift: number) => (90 + ((h >>> shift) % 110)).toString(16).padStart(2, '0')
  return `#${part(0)}${part(8)}${part(16)}`
}

function hash(text: string): number {
  let h = 2166136261
  for (const char of text) h = Math.imul(h ^ char.charCodeAt(0), 16777619)
  return h >>> 0
}

export function drawPlaceholder({ name, kind }: TextureRequest): Uint8ClampedArray {
  const pixels = new Uint8ClampedArray(16 * 16 * 4)
  const texture = name.split(':')[1]!
  let seed = hash(name) || 1
  const random = () => {
    seed ^= seed << 13
    seed ^= seed >>> 17
    seed ^= seed << 5
    return (seed >>> 0) / 2 ** 32
  }
  const set = (x: number, y: number, [r, g, b]: [number, number, number], light: number, alpha = 255) =>
    pixels.set([r * light, g * light, b * light, alpha], (y * 16 + x) * 4)

  if (name === UNKNOWN_TEXTURE) {
    for (let y = 0; y < 16; y++) {
      for (let x = 0; x < 16; x++) set(x, y, (x < 8) === (y < 8) ? [248, 0, 248] : [0, 0, 0], 1)
    }
    return pixels
  }

  if (kind === 'plant') {
    const stem = toRgb(/dead|dry|hanging/.test(texture) ? '#946428' : '#5f9137')
    const flower = FLOWERS.find(([pattern]) => pattern.test(texture))?.[1]
    for (let blade = 0; blade < (flower ? 2 : 7); blade++) {
      const x = flower ? 7 + blade : 2 + blade * 2
      const height = flower ? 10 : 6 + Math.floor(random() * 9)
      for (let y = 16 - height; y < 16; y++) set(x, y, stem, 0.8 + random() * 0.4)
    }
    if (flower) {
      for (let y = 3; y < 8; y++) {
        for (let x = 5; x < 11; x++) set(x, y, toRgb(flower), 0.85 + random() * 0.3)
      }
    }
    return pixels
  }

  const color = baseColor(texture)
  const bricks = /brick|tiles/.test(texture)
  const planks = /planks/.test(texture)
  const bark = /(log|stem)$/.test(texture)
  for (let y = 0; y < 16; y++) {
    for (let x = 0; x < 16; x++) {
      let light = 0.93 + random() * 0.14
      if (bricks && (y % 4 === 3 || (x + (y & 4)) % 8 === 7)) light *= 0.8
      if (planks && y % 4 === 3) light *= 0.78
      if (bark && x % 4 === 0) light *= 0.82
      if (kind === 'translucent') {
        const edge = x === 0 || y === 0 || x === 15 || y === 15
        set(x, y, color, 1, /water/.test(texture) ? 170 : edge ? 200 : 90)
      } else {
        const hole = kind === 'cutout' && random() < 0.2
        set(x, y, color, light, hole ? 0 : 255)
      }
    }
  }
  return pixels
}
