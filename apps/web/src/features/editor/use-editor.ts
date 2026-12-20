import { useCallback, useEffect, useRef, useState } from 'react'
import { applyEdit, getBuild, getHistory, goToEdit, placeBuild, type EditRequest, type History } from '@/lib/api'
import { warnAboutOthers } from './history'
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
  const [placing, setPlacing] = useState<{ generation: string; rotation: number } | null>(null)
  // An undo that would take back edits of other people waits for an answer.
  const [question, setQuestion] = useState<{ text: string; number: number; revision: number } | null>(null)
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
    } catch (e) {
      setMessage({ text: (e as Error).message, error: true })
    } finally {
      // After an error too: maybe somebody else has changed the project.
      await refresh()
      setPending(false)
    }
  }, [refresh])

  const edit = useCallback((request: EditRequest) => run(async () => {
    const { changed } = await applyEdit(mapId, request)
    return changed ? `Changed ${changed.toLocaleString('en')} ${changed === 1 ? 'block' : 'blocks'}` : 'Nothing to change'
  }), [mapId, run])

  /** Loads a generated build and shows it under the cursor. */
  const startPlacing = useCallback((generation: string, rotation = 0) => run(async () => {
    world?.showGhost(await getBuild(generation, rotation))
    setPlacing({ generation, rotation })
    // The chat input has the focus, but now R and Escape are for the map.
    if (document.activeElement instanceof HTMLElement) document.activeElement.blur()
    return null
  }), [world, run])

  const stopPlacing = useCallback(() => {
    world?.showGhost(null)
    setPlacing(null)
  }, [world])

  const rotate = () => {
    if (placing && !pending) void startPlacing(placing.generation, (placing.rotation + 1) % 4)
  }

  const goTo = (number: number) => {
    if (!history) return
    const { revision } = history
    const text = warnAboutOthers(history, number)
    if (text) {
      document.exitPointerLock() // the answer needs a cursor
      setQuestion({ text, number, revision })
    } else {
      void run(async () => {
        await goToEdit(mapId, number, revision)
        return null
      })
    }
  }

  /** Uses the revision from the question: if the project has changed since then, the server refuses. */
  const answer = (agreed: boolean) => {
    setQuestion(null)
    if (!agreed || !question) return
    void run(async () => {
      await goToEdit(mapId, question.number, question.revision)
      return null
    })
  }

  const current = history?.current ?? 0
  const last = history?.edits[0]?.number ?? 0
  const undo = !pending && current > 0 ? () => goTo(current - 1) : null
  const redo = !pending && current < last ? () => goTo(current + 1) : null

  // Edits can also come from another tab or another person.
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
      if (placing) {
        const corner = before && world.ghostCorner(before)
        if (!corner || pending) return
        stopPlacing()
        void run(async () => {
          const { changed } = await placeBuild(mapId, placing.generation, corner, placing.rotation)
          return `Placed, ${changed.toLocaleString('en')} blocks changed`
        })
        return
      }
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
  }, [world, tool, block, edit, placing, pending, stopPlacing, run, mapId])

  useEffect(() => {
    const onKeyDown = (e: KeyboardEvent) => {
      if (e.target instanceof Element && e.target.closest('input, textarea, [role=dialog]')) return
      if ((e.ctrlKey || e.metaKey) && (e.code === 'KeyZ' || e.code === 'KeyY')) {
        e.preventDefault()
        const action = e.code === 'KeyY' || e.shiftKey ? redo : undo
        action?.()
        return
      }
      if (e.ctrlKey || e.metaKey || e.altKey) return
      if (placing && e.code === 'KeyR') rotate()
      if (placing && e.code === 'Escape') stopPlacing()
      const picked = TOOLS[['Digit1', 'Digit2', 'Digit3', 'Digit4'].indexOf(e.code)]
      if (picked) {
        stopPlacing()
        setTool(picked)
      }
    }
    window.addEventListener('keydown', onKeyDown)
    return () => window.removeEventListener('keydown', onKeyDown)
  })

  return {
    mapId, tool, setTool, selection, setSelection, block, setBlock,
    placing, startPlacing, stopPlacing, rotate,
    history, undo, redo, goTo, question, answer, edit, pending, message, setMessage, run,
  }
}
