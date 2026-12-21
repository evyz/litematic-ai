import { useEffect, useState } from 'react'
import { Tabs, TabsContent, TabsList, TabsTrigger } from '@/components/ui/tabs'
import { getBlocks, type BlockCount, type MapDetails } from '@/lib/api'
import { COMMON_BLOCKS, shortName } from '@/world/blocks/common'
import { BlocksTab } from './blocks-tab'
import { EditTab } from './edit-tab'
import { HistoryTab } from './history-tab'
import type { World } from '@/world/world'
import type { Editor } from './use-editor'
import { VersionsTab } from './versions-tab'

export interface RuleDraft {
  id: number
  from: string
  to: string
}

export const BLOCK_LIST = 'block-names'

let lastId = 0
export const newRule = (from = ''): RuleDraft => ({ id: ++lastId, from, to: '' })

export function Sidebar({ editor, map, world }: { editor: Editor; map: MapDetails; world: World }) {
  const [tab, setTab] = useState('edit')
  const [rules, setRules] = useState(() => [newRule()])
  const blocks = useBlocks(editor)
  const names = new Set([...(blocks ?? []).map((b) => shortName(b.name)), ...COMMON_BLOCKS])

  const replace = (name: string) => {
    setRules((old) => [...old.filter((r) => r.from || r.to), newRule(name)])
    setTab('edit')
  }

  return (
    <Tabs value={tab} onValueChange={setTab} className="flex max-h-full min-h-0 w-80 max-w-full flex-col gap-3 rounded-lg border bg-background/90 p-3 backdrop-blur-sm">
      <TabsList className="w-full">
        <TabsTrigger value="edit">Edit</TabsTrigger>
        <TabsTrigger value="blocks">Blocks</TabsTrigger>
        <TabsTrigger value="history">History</TabsTrigger>
        <TabsTrigger value="versions">Versions</TabsTrigger>
      </TabsList>
      <datalist id={BLOCK_LIST}>
        {[...names].map((name) => <option key={name} value={name} />)}
      </datalist>
      <div className="min-h-0 overflow-y-auto">
        <TabsContent value="edit"><EditTab editor={editor} rules={rules} setRules={setRules} blocks={blocks} /></TabsContent>
        <TabsContent value="blocks"><BlocksTab blocks={blocks} onReplace={replace} /></TabsContent>
        <TabsContent value="history"><HistoryTab editor={editor} /></TabsContent>
        <TabsContent value="versions"><VersionsTab editor={editor} map={map} world={world} /></TabsContent>
      </div>
    </Tabs>
  )
}

/** Counts are loaded again after every edit, undo and redo. */
function useBlocks({ mapId, history }: Editor): BlockCount[] | null {
  const [blocks, setBlocks] = useState<BlockCount[] | null>(null)
  useEffect(() => {
    const abort = new AbortController()
    getBlocks(mapId, abort.signal).then(setBlocks, () => {
      // Only suggestions and the list suffer, other requests will report the problem.
    })
    return () => abort.abort()
  }, [mapId, history])
  return blocks
}
