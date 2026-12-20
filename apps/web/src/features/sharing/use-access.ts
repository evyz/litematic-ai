import { useEffect } from 'react'
import { onAccountEvent } from '@/lib/account-events'
import type { World } from '@/world/world'

/** Calls back now and each time when invites, members or the list of projects may have changed. */
export function useAccessChange(world: World | null, refresh: () => void) {
  useEffect(() => {
    refresh()
    if (!world) return onAccountEvent('access', refresh)
    const unsubscribe = [
      world.subscribe('access', refresh),
      world.subscribe('connection', (status) => {
        if (status === 'online') refresh()
      }),
    ]
    return () => unsubscribe.forEach((stop) => stop())
  }, [world, refresh])
}
