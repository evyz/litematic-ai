import { useEffect, useSyncExternalStore } from 'react'
import { chooseTexturePack, getSettings, getTexturePack, textureUrl } from '@/lib/api'
import { onTexturePackChange, setTexturePack, texturePack } from '@/world/render/textures'

/** Turns on a pack for every map of this tab, null for the bundled textures. */
export async function applyTexturePack(id: string | null) {
  if (!id) {
    setTexturePack(null)
    return
  }
  const pack = await getTexturePack(id)
  setTexturePack({ id, name: pack.name, names: new Set(pack.textures), url: (name) => textureUrl(id, name) })
}

/** Saves the choice for every device and turns the pack on here. */
export async function choosePack(id: string | null) {
  await chooseTexturePack(id)
  await applyTexturePack(id)
}

export const fileSize = (bytes: number) =>
  bytes < 1 << 20 ? `${Math.max(1, Math.round(bytes / 1024))} KB` : `${(bytes / (1 << 20)).toFixed(bytes < 10 << 20 ? 1 : 0)} MB`

export const describePack = (p: { resolution: number; count: number; size: number }) =>
  `${p.resolution}x · ${p.count.toLocaleString('en')} ${p.count === 1 ? 'texture' : 'textures'} · ${fileSize(p.size)}`

/** After the login: the pack chosen on any device. A missing pack leaves the bundled textures. */
export function useChosenTexturePack() {
  useEffect(() => {
    let cancelled = false
    getSettings()
      .then(({ texturePack: id }) => (cancelled ? undefined : applyTexturePack(id)))
      .catch((error: unknown) => console.warn('Cannot load the texture pack', error))
    return () => {
      cancelled = true
      setTexturePack(null)
    }
  }, [])
}

export const useCurrentTexturePack = () => useSyncExternalStore(onTexturePackChange, texturePack)
