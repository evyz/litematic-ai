import { cn } from 'cn'
import type { EditRequest } from '@/lib/api'
import { shortName } from '@/world/blocks/common'
import type { Editor } from './use-editor'

const time = new Intl.DateTimeFormat('en', { dateStyle: 'medium', timeStyle: 'short' })

export function HistoryTab({ editor }: { editor: Editor }) {
  const { history, pending, goTo } = editor
  if (!history) return <p className="text-xs text-muted-foreground">Loading…</p>
  const { current, edits } = history
  return (
    <div className="grid gap-2 p-px">
      <p className="text-xs text-muted-foreground">Click an entry to return the build to that moment.</p>
      <ol className="grid gap-1">
        {edits.map((edit) => (
          <Entry
            key={edit.number} title={describe(edit.operation)}
            details={`${edit.changed.toLocaleString('en')} changed · ${time.format(new Date(edit.createdAt))}`}
            active={edit.number === current} undone={edit.number > current}
            disabled={pending} onClick={() => void goTo(edit.number)}
          />
        ))}
        <Entry title="Imported file" active={current === 0} disabled={pending} onClick={() => void goTo(0)} />
      </ol>
    </div>
  )
}

interface EntryProps {
  title: string
  details?: string
  active: boolean
  undone?: boolean
  disabled: boolean
  onClick: () => void
}

function Entry({ title, details, active, undone, disabled, onClick }: EntryProps) {
  return (
    <li>
      <button
        type="button" aria-current={active} disabled={disabled || active} onClick={onClick}
        className={cn(
          'w-full rounded-md border border-transparent px-2 py-1.5 text-left text-xs enabled:hover:bg-muted',
          active && 'border-border bg-muted',
          undone && 'opacity-50',
        )}
      >
        <span className="block font-medium break-words">{title}</span>
        {(details || undone) && (
          <span className="text-muted-foreground tabular-nums">{undone && 'Undone · '}{details}</span>
        )}
      </button>
    </li>
  )
}

function describe({ type, from, to, block = '', rules = [], name }: EditRequest): string {
  if (type === 'place') return `AI: ${name || 'build'}`
  if (type === 'replace') return rules.map((r) => `${shortName(r.from)} → ${shortName(r.to)}`).join(', ')
  const single = from.join() === to.join()
  if (block === 'air') return single ? 'Remove a block' : 'Delete blocks'
  return `${single ? 'Place' : 'Fill with'} ${shortName(block)}`
}
