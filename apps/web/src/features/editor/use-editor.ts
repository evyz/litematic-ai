import { useCallback, useEffect, useRef, useState } from 'react'
import { applyEdit, getHistory, goToEdit, type EditRequest, type History } from '@/lib/api'
import type { Box } from '@/world/selection'
import type { World } from '@/world/world'

export type Tool = 'look' | 'select' | 'place' | 'remove'
export const TOOLS: Tool[] = ['look', 'select', 'place', 'remove']

export type Editor = ReturnType<typeof useEditor>

/** Tools, the selection and the history of one project. The server changes the blocks. */
export function useEditor(world: World | null, mapId: string) {
  const [tool, setTool] = useState<Tool>('look')
  const [selection, setSelection] = useState<Box | null>(null)
  const [block, setBlock] = useState('stone')
  const [history, setHistory] = useState<History | null>(null)
  const [pending, setPending] = useState(false)
  const [message, setMessage] = useState<{ text: string; error: boolean } | null>(null)
  // The next click of the select tool sets the second corner.
  const secondCorner = useRef(false)
  const requests = useRef(0)

  const refresh = useCallback(async () => {
    const request = ++requests.current
    try {
      const next = await getHistory(mapId)
      if (request === requests.current) setHistory(next) // a later request knows better
    } catch (e) {
      setMessage({ text: (e as Error).message, error: true })
    }
  }, [mapId])

  const run = useCallback(async (action: () => Promise<string | null>) => {
    setPending(true)
    try {
      const text = await action()
      setMessage(text ? { text, error: false } : null)
      await refresh()
    } catch (e) {
      setMessage({ text: (e as Error).message, error: true })
    } finally {
      setPending(false)
    }
  }, [refresh])

  const edit = useCallback((request: EditRequest) => run(async () => {
    const { changed } = await applyEdit(mapId, request)
    return changed ? `Changed ${changed.toLocaleString('en')} ${changed === 1 ? 'block' : 'blocks'}` : 'Nothing to change'
  }), [mapId, run])

  const goTo = useCallback((number: number) => run(async () => {
    await goToEdit(mapId, number)
    return null
  }), [mapId, run])

  const current = history?.current ?? 0
  const last = history?.edits[0]?.number ?? 0
  const undo = !pending && current > 0 ? () => goTo(current - 1) : null
  const redo = !pending && current < last ? () => goTo(current + 1) : null

  // Edits can also come from another tab.
  useEffect(() => {
    void refresh()
    return world?.subscribe('edited', () => void refresh())
  }, [world, refresh])

  useEffect(() => world?.showSelection(selection), [world, selection])

  useEffect(() => {
    secondCorner.current = false
  }, [tool])

  useEffect(() => {
    if (!world) return
    world.onClick = ({ block: hit, before }) => {
      if (tool === 'select') {
        const second = secondCorner.current
        secondCorner.current = !second
        setSelection((old) => (second && old ? { from: old.from, to: hit } : { from: hit, to: hit }))
      }
      if (tool === 'place' && before) void edit({ type: 'fill', from: before, to: before, block })
      if (tool === 'remove') void edit({ type: 'fill', from: hit, to: hit, block: 'air' })
    }
    return () => {
      world.onClick = null
    }
  }, [world, tool, block, edit])

  useEffect(() => {
    const onKeyDown = (e: KeyboardEvent) => {
      if (e.target instanceof Element && e.target.closest('input, textarea, [role=dialog]')) return
      if ((e.ctrlKey || e.metaKey) && (e.code === 'KeyZ' || e.code === 'KeyY')) {
        e.preventDefault()
        const action = e.code === 'KeyY' || e.shiftKey ? redo : undo
        void action?.()
        return
      }
      if (e.ctrlKey || e.metaKey || e.altKey) return
      const picked = TOOLS[['Digit1', 'Digit2', 'Digit3', 'Digit4'].indexOf(e.code)]
      if (picked) setTool(picked)
    }
    window.addEventListener('keydown', onKeyDown)
    return () => window.removeEventListener('keydown', onKeyDown)
  })

  return {
    mapId, tool, setTool, selection, setSelection, block, setBlock,
    history, undo, redo, goTo, edit, pending, message, setMessage, run,
  }
}
