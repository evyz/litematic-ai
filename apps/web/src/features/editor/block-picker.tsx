import { useEffect, useState } from 'react'
import { cn } from 'cn'
import { AsteriskIcon } from 'lucide-react'
import { Button } from '@/components/ui/button'
import { Dialog, DialogContent, DialogDescription, DialogTitle, DialogTrigger } from '@/components/ui/dialog'
import { Input } from '@/components/ui/input'
import type { BlockCount } from '@/lib/api'
import { rememberBlocks, useRecentBlocks } from '@/lib/recent-blocks'
import { COMMON_BLOCKS, shortName } from '@/world/blocks/common'
import { isKnownBlock } from '@/world/blocks/registry'
import { blockIcon } from '@/world/render/block-icon'
import { readableName, searchBlocks } from './block-search'
import { BLOCK_LIST } from './sidebar'
import { Hint } from '@/components/hint'

/** A cube with the textures of the block. Air gets an empty frame, * a star. */
export function BlockIcon({ name, className }: { name: string; className?: string }) {
  const [url, setUrl] = useState<string | null>(null)
  const block = name.trim()
  const drawable = block !== '' && block !== '*' && isKnownBlock(block)

  useEffect(() => {
    setUrl(null)
    if (!drawable) return
    let current = true
    void blockIcon(block).then((icon) => current && setUrl(icon))
    return () => {
      current = false
    }
  }, [block, drawable])

  const size = cn('size-6 shrink-0', className)
  if (block === '*') return <AsteriskIcon className={cn(size, 'text-muted-foreground')} />
  if (url) return <img src={url} alt="" className={cn(size, '[image-rendering:pixelated]')} />
  return <span className={cn(size, 'rounded-sm border border-dashed border-muted-foreground/50')} />
}

interface FieldProps {
  value: string
  onChange: (block: string) => void
  /** Blocks of the project, they are offered before the others. */
  projectBlocks: BlockCount[] | null
  label: string
  id?: string
  placeholder?: string
}

/** A block can be typed, with a state too, or chosen in a list with search. */
export function BlockField({ value, onChange, projectBlocks, label, id, placeholder }: FieldProps) {
  return (
    <div className="flex min-w-0 flex-1 items-center gap-1">
      <BlockPicker projectBlocks={projectBlocks} label={label} onPick={onChange}>
        <Hint text="Choose in a list">
          <Button type="button" size="icon" variant="outline" className="shrink-0" aria-label={`${label}: choose in a list`}>
            <BlockIcon name={value} className="size-5" />
          </Button>
        </Hint>
      </BlockPicker>
      <Input id={id} aria-label={id ? undefined : label} placeholder={placeholder} list={BLOCK_LIST} value={value} onChange={(e) => onChange(e.target.value)} />
    </div>
  )
}

interface PickerProps {
  projectBlocks: BlockCount[] | null
  label: string
  onPick: (block: string) => void
  children: React.ReactNode
}

function BlockPicker({ projectBlocks, label, onPick, children }: PickerProps) {
  const [open, setOpen] = useState(false)
  const [query, setQuery] = useState('')
  const recent = useRecentBlocks()
  const inProject = [...(projectBlocks ?? [])].sort((a, b) => b.count - a.count).map((b) => shortName(b.name))

  const pick = (block: string) => {
    rememberBlocks(block)
    onPick(block)
    setOpen(false)
  }

  const typed = query.trim().toLowerCase().replaceAll(' ', '_')
  const found = searchBlocks(query, [...recent, ...inProject, ...COMMON_BLOCKS])
  // Any block can be used, also one that is not in the lists. A typo is offered only when nothing is found.
  const known = isKnownBlock(typed)
  const custom = typed && !found.includes(shortName(typed)) && (known || !found.length) ? typed : null
  const first = (known && custom) || found[0] || custom
  const sections: [string, string[]][] = query.trim()
    ? [['Found', found]]
    : [['Recent', recent], ['In this project', inProject], ['All', searchBlocks('', COMMON_BLOCKS)]]

  return (
    <Dialog open={open} onOpenChange={(next) => {
      setOpen(next)
      if (next) setQuery('')
    }}>
      <DialogTrigger asChild>{children}</DialogTrigger>
      <DialogContent className="flex max-h-[85dvh] flex-col sm:max-w-md">
        <DialogTitle>{label}</DialogTitle>
        <DialogDescription className="sr-only">Search by name or by id, like oak planks or oak_planks</DialogDescription>
        <Input
          autoFocus aria-label="Search blocks" placeholder="Oak planks or oak_planks" value={query}
          onChange={(e) => setQuery(e.target.value)}
          onKeyDown={(e) => {
            if (e.key === 'Enter' && first) {
              e.preventDefault()
              pick(first)
            }
          }}
        />
        <div className="-mx-2 min-h-0 overflow-y-auto px-2">
          {custom && (
            <Row block={custom} onPick={pick} note={known ? 'Use as typed' : 'Minecraft may not know it'} />
          )}
          {sections.map(([title, blocks]) => blocks.length > 0 && (
            <section key={title} className="mb-3">
              <h3 className="mb-1 px-2 text-xs font-medium text-muted-foreground">{title}</h3>
              <ul>
                {[...new Set(blocks)].map((block) => (
                  <li key={block}><Row block={block} onPick={pick} /></li>
                ))}
              </ul>
            </section>
          ))}
          {query.trim() && !found.length && !custom && <p className="px-2 text-xs text-muted-foreground">No blocks</p>}
        </div>
      </DialogContent>
    </Dialog>
  )
}

function Row({ block, onPick, note }: { block: string; onPick: (block: string) => void; note?: string }) {
  return (
    <button
      type="button" onClick={() => onPick(block)}
      className="flex w-full items-center gap-2 rounded-md px-2 py-1 text-left hover:bg-muted focus-visible:bg-muted focus-visible:outline-none"
    >
      <BlockIcon name={block} />
      <span className="min-w-0 flex-1">
        <span className="block truncate text-sm">{readableName(block) || block}</span>
        <span className="block truncate font-mono text-xs text-muted-foreground">{block}</span>
      </span>
      {note && <span className="shrink-0 text-xs text-muted-foreground">{note}</span>}
    </button>
  )
}
