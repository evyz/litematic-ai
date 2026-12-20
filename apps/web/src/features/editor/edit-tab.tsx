import { ArrowRightIcon, PlusIcon, XIcon } from 'lucide-react'
import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'
import { Label } from '@/components/ui/label'
import { getMap, type BlockCount } from '@/lib/api'
import { isKnownBlock } from '@/world/blocks/registry'
import { boxSize, type Box, type Vec3 } from '@/world/selection'
import { BlockField } from './block-picker'
import { newRule, type RuleDraft } from './sidebar'
import type { Editor } from './use-editor'

interface Props {
  editor: Editor
  rules: RuleDraft[]
  setRules: (rules: RuleDraft[]) => void
  blocks: BlockCount[] | null
}

export function EditTab({ editor, rules, setRules, blocks }: Props) {
  const { selection, pending, block } = editor
  const ready = selection !== null && !pending
  const filled = rules.filter((r) => r.from.trim() && r.to.trim())
  const setRule = (id: number, change: Partial<RuleDraft>) =>
    setRules(rules.map((r) => (r.id === id ? { ...r, ...change } : r)))
  const unknown = [...new Set([block, ...rules.map((r) => r.to)])].filter((b) => b.trim() && !isKnownBlock(b))

  return (
    <div className="grid gap-5 p-px">
      <Selection editor={editor} />

      <form
        className="grid gap-2"
        onSubmit={(e) => {
          e.preventDefault()
          if (ready && filled.length) {
            void editor.edit({ type: 'replace', ...selection, rules: filled.map(({ from, to }) => ({ from, to })) })
          }
        }}
      >
        <h2 className="text-sm font-medium">Replace blocks</h2>
        {rules.map((rule) => (
          <div key={rule.id} className="flex items-center gap-1">
            <BlockField label="Find" placeholder="grass_block" projectBlocks={blocks} value={rule.from} onChange={(from) => setRule(rule.id, { from })} />
            <ArrowRightIcon className="size-4 shrink-0 text-muted-foreground" />
            <BlockField label="Replace with" placeholder="air" projectBlocks={blocks} value={rule.to} onChange={(to) => setRule(rule.id, { to })} />
            <Button
              type="button" size="icon-sm" variant="ghost" aria-label="Remove the rule" disabled={rules.length === 1}
              onClick={() => setRules(rules.filter((r) => r.id !== rule.id))}
            >
              <XIcon />
            </Button>
          </div>
        ))}
        <p className="text-xs text-muted-foreground">* is any block except air. A state can be set too: oak_log[axis=x]</p>
        <div className="flex gap-2">
          <Button type="button" variant="outline" size="sm" onClick={() => setRules([...rules, newRule()])}><PlusIcon /> Rule</Button>
          <Button type="submit" size="sm" className="flex-1" disabled={!ready || !filled.length}>Replace</Button>
        </div>
      </form>

      <div className="grid gap-2">
        <Label htmlFor="block">Block to place or fill with</Label>
        <BlockField id="block" label="Block to place or fill with" projectBlocks={blocks} value={block} onChange={editor.setBlock} />
        <div className="flex gap-2">
          <Button
            size="sm" variant="outline" className="flex-1" disabled={!ready || !block.trim()}
            onClick={() => void editor.edit({ type: 'fill', ...selection!, block })}
          >
            Fill selection
          </Button>
          <Button
            size="sm" variant="outline" className="flex-1" disabled={!ready}
            onClick={() => void editor.edit({ type: 'fill', ...selection!, block: 'air' })}
          >
            Delete blocks
          </Button>
        </div>
      </div>

      {unknown.length > 0 && (
        <p className="text-xs text-amber-400">Check the name, Minecraft may not know it: {unknown.join(', ')}</p>
      )}
    </div>
  )
}

function Selection({ editor }: { editor: Editor }) {
  const { selection, setSelection } = editor
  const size = selection && boxSize(selection)

  const selectAll = () => editor.run(async () => {
    const { columns } = await getMap(editor.mapId)
    if (!columns.length) return 'The project is empty'
    const min = (pick: (c: (typeof columns)[number]) => number) => Math.min(...columns.map(pick)) * 16
    const max = (pick: (c: (typeof columns)[number]) => number) => Math.max(...columns.map(pick)) * 16 + 15
    setSelection({
      from: [min((c) => c.cx), min((c) => c.minCy), min((c) => c.cz)],
      to: [max((c) => c.cx), max((c) => c.maxCy), max((c) => c.cz)],
    })
    return null
  })

  return (
    <div className="grid gap-2">
      <div className="flex items-center gap-1">
        <h2 className="mr-auto text-sm font-medium">Selection</h2>
        <Button size="xs" variant="ghost" onClick={() => void selectAll()}>Whole build</Button>
        <Button size="xs" variant="ghost" disabled={!selection} onClick={() => setSelection(null)}>Clear</Button>
      </div>
      {selection && size ? (
        <>
          <Corner label="From" corner="from" selection={selection} onChange={setSelection} />
          <Corner label="To" corner="to" selection={selection} onChange={setSelection} />
          <p className="text-xs text-muted-foreground tabular-nums">
            {size.join(' × ')} = {(size[0] * size[1] * size[2]).toLocaleString('en')} positions
          </p>
        </>
      ) : (
        <p className="text-xs text-muted-foreground">Press 2 and click two opposite corners of the area.</p>
      )}
    </div>
  )
}

interface CornerProps {
  label: string
  corner: keyof Box
  selection: Box
  onChange: (box: Box) => void
}

function Corner({ label, corner, selection, onChange }: CornerProps) {
  const value = selection[corner]
  const commit = (axis: number, input: HTMLInputElement) => {
    if (!Number.isInteger(input.valueAsNumber)) {
      input.value = String(value[axis])
      return
    }
    if (input.valueAsNumber === value[axis]) return
    onChange({ ...selection, [corner]: value.map((v, i) => (i === axis ? input.valueAsNumber : v)) as Vec3 })
  }
  return (
    <div className="flex items-center gap-1">
      <span className="w-10 shrink-0 text-xs text-muted-foreground">{label}</span>
      {value.map((v, axis) => (
        <Input
          // The key puts a new value into the field when the selection changes elsewhere.
          key={`${axis}:${v}`} type="number" step={1} defaultValue={v} aria-label={`${label} ${'XYZ'[axis]}`}
          onBlur={(e) => commit(axis, e.currentTarget)}
          onKeyDown={(e) => e.key === 'Enter' && commit(axis, e.currentTarget)}
        />
      ))}
    </div>
  )
}
