import { BoxSelectIcon, EraserIcon, HandIcon, MoveIcon, PlusIcon, Redo2Icon, Undo2Icon } from 'lucide-react'
import { Button } from '@/components/ui/button'
import type { Editor, Tool } from './use-editor'
import { Hint } from '@/components/hint'

const TOOLS: { tool: Tool; label: string; icon: typeof HandIcon }[] = [
  { tool: 'look', label: 'Look around', icon: HandIcon },
  { tool: 'select', label: 'Select an area: click two corners', icon: BoxSelectIcon },
  { tool: 'place', label: 'Place blocks', icon: PlusIcon },
  { tool: 'remove', label: 'Remove blocks', icon: EraserIcon },
  { tool: 'builds', label: 'Move a build placed from a chat: click it', icon: MoveIcon },
]

export function Toolbar({ editor }: { editor: Editor }) {
  return (
    <div className="flex gap-1 rounded-lg border bg-background/85 p-1 backdrop-blur-sm">
      {TOOLS.map(({ tool, label, icon: Icon }, i) => (
        <Hint key={tool} text={`${label} (${i + 1})`}>
          <Button
            size="icon" variant={editor.tool === tool ? 'default' : 'ghost'}
            aria-label={label} aria-pressed={editor.tool === tool}
            onClick={() => editor.setTool(tool)}
          >
            <Icon />
          </Button>
        </Hint>
      ))}
      <div className="mx-1 w-px bg-border" />
      <Hint text="Undo (Ctrl+Z)">
        <Button size="icon" variant="ghost" aria-label="Undo" disabled={!editor.undo} onClick={() => editor.undo?.()}>
          <Undo2Icon />
        </Button>
      </Hint>
      <Hint text="Redo (Ctrl+Y)">
        <Button size="icon" variant="ghost" aria-label="Redo" disabled={!editor.redo} onClick={() => editor.redo?.()}>
          <Redo2Icon />
        </Button>
      </Hint>
    </div>
  )
}
