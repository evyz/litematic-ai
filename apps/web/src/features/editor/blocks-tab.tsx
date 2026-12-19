import { useState } from 'react'
import { Input } from '@/components/ui/input'
import type { BlockCount } from '@/lib/api'
import { shortName } from '@/world/blocks/common'

interface Props {
  blocks: BlockCount[] | null
  onReplace: (name: string) => void
}

export function BlocksTab({ blocks, onReplace }: Props) {
  const [query, setQuery] = useState('')
  if (!blocks) return <p className="text-xs text-muted-foreground">Counting blocks…</p>
  const found = blocks.filter((b) => b.name.includes(query.trim().toLowerCase().replaceAll(' ', '_')))
  return (
    <div className="grid gap-2 p-px">
      <Input aria-label="Search blocks" placeholder="Search" value={query} onChange={(e) => setQuery(e.target.value)} />
      <p className="text-xs text-muted-foreground">Click a block to replace it.</p>
      <ul>
        {found.map(({ name, count }) => (
          <li key={name}>
            <button
              type="button" onClick={() => onReplace(shortName(name))}
              className="flex w-full justify-between gap-3 rounded-md px-2 py-1 text-left text-xs hover:bg-muted"
            >
              <span className="break-all">{shortName(name)}</span>
              <span className="text-muted-foreground tabular-nums">{count.toLocaleString('en')}</span>
            </button>
          </li>
        ))}
      </ul>
      {!found.length && <p className="text-xs text-muted-foreground">No blocks</p>}
    </div>
  )
}
