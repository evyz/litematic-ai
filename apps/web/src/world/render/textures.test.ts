import { describe, expect, it } from 'vitest'
import { layerSize, onTexturePackChange, setTexturePack, texturePack } from './textures'

describe('texture packs', () => {
  it('fit the widest texture into a power of two from 16 to 128', () => {
    expect(layerSize([])).toBe(16)
    expect(layerSize([16, 16])).toBe(16)
    expect(layerSize([16, 32])).toBe(32)
    expect(layerSize([20])).toBe(32)
    expect(layerSize([64, 16])).toBe(64)
    expect(layerSize([512])).toBe(128)
  })

  it('tell open maps about a new pack only once', () => {
    const changes: (string | undefined)[] = []
    const stop = onTexturePackChange(() => changes.push(texturePack()?.id))
    const pack = { id: 'a', name: 'A', names: new Set<string>(), url: (name: string) => name }
    setTexturePack(pack)
    setTexturePack({ ...pack })
    setTexturePack(null)
    stop()
    setTexturePack(pack)
    expect(changes).toEqual(['a', undefined])
    setTexturePack(null)
  })
})
