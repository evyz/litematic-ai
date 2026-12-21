import { useEffect, useState } from 'react'
import { cn } from 'cn'
import type { ConnectionStatus } from '@/world/events'
import type { World } from '@/world/world'

export const panel = 'rounded-lg border bg-background/85 backdrop-blur-sm'

/** Separate from the viewer, so that looking around redraws only this panel. */
export function Info({ world, message }: { world: World; message: { text: string; error: boolean } | null }) {
  const [target, setTarget] = useState<string | null>(null)
  const [status, setStatus] = useState<ConnectionStatus>('connecting')

  useEffect(() => {
    const unsubscribe = [
      world.subscribe('target', setTarget),
      world.subscribe('connection', setStatus),
    ]
    return () => unsubscribe.forEach((stop) => stop())
  }, [world])

  return (
    <div className={cn(panel, 'grid max-w-full gap-0.5 px-3 py-2 text-xs tabular-nums')}>
      {status === 'offline' && <p className="text-destructive">Connection lost, reconnecting…</p>}
      {message && <p role="status" className={cn(message.error && 'text-destructive')}>{message.text}</p>}
      {target && <p className="font-medium break-all">{target}</p>}
      <p className="text-muted-foreground">Drag to look, WASD to move, Space and Shift for height</p>
    </div>
  )
}

export function Crosshair() {
  return (
    <div className="pointer-events-none absolute top-1/2 left-1/2 size-5 -translate-1/2 mix-blend-difference">
      <div className="absolute top-0 left-1/2 h-full w-0.5 -translate-x-1/2 bg-white" />
      <div className="absolute top-1/2 left-0 h-0.5 w-full -translate-y-1/2 bg-white" />
    </div>
  )
}
