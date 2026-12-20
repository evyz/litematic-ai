import { shortName } from '@/world/blocks/common'

/** "minecraft:oak_log[axis=x]" becomes "Oak Log". */
export function readableName(id: string): string {
  return shortName(id).replace(/\[.*/, '').split('_').filter(Boolean)
    .map((word) => word[0]!.toUpperCase() + word.slice(1)).join(' ')
}

const normalize = (text: string) => shortName(text.trim().toLowerCase()).replace(/[\s_:]+/g, ' ').trim()

/**
 * Blocks whose readable name or id has every word of the query. Ids that start with the query go first,
 * otherwise the order of names stays. Repeated names are dropped.
 */
export function searchBlocks(query: string, names: Iterable<string>): string[] {
  const unique = [...new Set([...names].map(shortName))]
  const words = normalize(query).split(' ').filter(Boolean)
  if (!words.length) return unique
  const start = words.join(' ')
  const found = unique.filter((id) => {
    const text = `${normalize(id)} ${readableName(id).toLowerCase()}`
    return words.every((word) => text.includes(word))
  })
  const first = found.filter((id) => normalize(id).startsWith(start))
  return [...first, ...found.filter((id) => !first.includes(id))]
}
