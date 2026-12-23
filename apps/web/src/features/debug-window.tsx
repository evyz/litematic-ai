import { useEffect, useState } from 'react'
import type { DebugInfo, World } from '@/world/world'

const number = new Intl.NumberFormat('en')

export function DebugWindow({ world }: { world: World }) {
  const [info, setInfo] = useState<DebugInfo | null>(null)

  useEffect(() => {
    const timer = setInterval(() => setInfo(world.debugInfo()), 250)
    return () => clearInterval(timer)
  }, [world])

  if (!info) return null
  const rows: [string, string][] = [
    ['FPS', String(Math.round(info.fps))],
    ['1% low', String(Math.round(info.low))],
    ['CPU', `${info.cpu.toFixed(1)} ms`],
    ['GPU', info.gpu === null ? 'n/a' : `${info.gpu.toFixed(1)} ms`],
    ['Canvas', info.canvas.join(' × ')],
    ['Position', info.position.map((v) => v.toFixed(1)).join(' ')],
    ['Chunk', info.chunk.join(' ')],
    ['Facing', `${info.facing} (${info.yaw}° / ${info.pitch}°)`],
    ['Sections', number.format(info.sections)],
    ['Draw calls', number.format(info.drawCalls)],
    ['Triangles', number.format(info.triangles)],
    ['Geometries', number.format(info.geometries)],
  ]
  return (
    <dl
      aria-label="Debug window"
      className="grid w-fit grid-cols-[auto_auto] gap-x-4 gap-y-0.5 rounded-lg border bg-background/85 px-3 py-2 font-mono text-xs tabular-nums backdrop-blur-sm"
    >
      {rows.map(([label, value]) => (
        <div key={label} className="contents">
          <dt className="text-muted-foreground">{label}</dt>
          <dd>{value}</dd>
        </div>
      ))}
    </dl>
  )
}
