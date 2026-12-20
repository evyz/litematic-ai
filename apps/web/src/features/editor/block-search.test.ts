import { describe, expect, it } from 'vitest'
import { readableName, searchBlocks } from './block-search'

describe('readableName', () => {
  it('drops the namespace and the state', () => {
    expect(readableName('minecraft:oak_log[axis=x]')).toBe('Oak Log')
    expect(readableName('stone')).toBe('Stone')
  })
})

describe('searchBlocks', () => {
  const names = ['stone', 'oak_planks', 'spruce_planks', 'minecraft:oak_log', 'polished_andesite', 'oak_planks']

  it('finds by the readable name and by the id', () => {
    expect(searchBlocks('Oak Planks', names)).toEqual(['oak_planks'])
    expect(searchBlocks('oak_planks', names)).toEqual(['oak_planks'])
    expect(searchBlocks('minecraft:oak_log', names)).toEqual(['oak_log'])
  })

  it('needs every word, in any order', () => {
    expect(searchBlocks('planks oak', names)).toEqual(['oak_planks'])
    expect(searchBlocks('planks', names)).toEqual(['oak_planks', 'spruce_planks'])
  })

  it('puts ids that start with the query first', () => {
    expect(searchBlocks('andesite', [...names, 'andesite'])).toEqual(['andesite', 'polished_andesite'])
  })

  it('returns everything once without a query', () => {
    expect(searchBlocks('  ', names)).toEqual(['stone', 'oak_planks', 'spruce_planks', 'oak_log', 'polished_andesite'])
  })
})
