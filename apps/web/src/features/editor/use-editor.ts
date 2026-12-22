import { useCallback, useEffect, useRef, useState } from 'react'
import {
  ApiError, applyEdit, getBuild, getGroupAt, getGroupBlocks, getHistory, goToEdit, moveGroup, placeBuild,
  removeGroup, ungroup, type BuildGroup, type EditRequest, type History,
} from '@/lib/api'
import { rememberBlocks } from '@/lib/recent-blocks'
import { warnAboutOthers } from './history'
import type { Held } from '@/world/people'
import type { Box } from '@/world/selection'
import type { World } from '@/world/world'

export type Tool = 'look' | 'select' | 'place' | 'remove' | 'builds'
export const TOOLS: Tool[] = ['look', 'select', 'place', 'remove', 'builds']

/** A build that follows the cursor: a new one from a chat, or one on the map that is being moved. */
export type Placing =
  | { kind: 'generation'; generation: string; rotation: number }
  | { kind: 'group'; group: BuildGroup; rotation: number }

const groupBox = ({ id, x, y, z, sx, sy, sz }: BuildGroup): Held =>
  ({ group: id, from: [x, y, z], to: [x + sx - 1, y + sy - 1, z + sz - 1] })

/** The server says the same, but the user needs to know what to do next. */
function groupError(e: unknown) {
  if (e instanceof ApiError && e.status === 409) return new Error('Somebody has just moved this build. Click it again to take it from its new place')
  if (e instanceof ApiError && e.status === 404) return new Error('This build is gone: somebody has deleted or ungrouped it')
  return e
}

export type Editor = ReturnType<typeof useEditor>

/** Tools, the selection and the history of one project. The server changes the blocks. */
export function useEditor(world: World | null, mapId: string) {
  const [selection, setSelection] = useState<Box | null>(null)
  const [block, setBlock] = useState('stone')
  const [history, setHistory] = useState<History | null>(null)
  const [pending, setPending] = useState(false)
  const [tool, setToolState] = useState<Tool>('look')
  const [placing, setPlacing] = useState<Placing | null>(null)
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
    // Deleting is not choosing a block.
    rememberBlocks(...[request.block ?? '', ...(request.rules ?? []).map((r) => r.to)].filter((b) => b !== 'air'))
    return changed ? `Changed ${changed.toLocaleString('en')} ${changed === 1 ? 'block' : 'blocks'}` : 'Nothing to change'
  }), [mapId, run])

  /** Loads the blocks of the build and shows them under the cursor. */
  const hold = useCallback(async (next: Placing) => {
    const build = next.kind === 'generation'
      ? await getBuild(next.generation, next.rotation)
      : await getGroupBlocks(mapId, next.group.id, next.rotation).catch((e: unknown) => {
        throw groupError(e)
      })
    world?.showGhost(build)
    world?.showHeld(next.kind === 'group' ? groupBox(next.group) : null)
    setPlacing(next)
    // The chat input has the focus, but now R and Escape are for the map.
    if (document.activeElement instanceof HTMLElement) document.activeElement.blur()
    return null
  }, [world, mapId])

  const startPlacing = useCallback((generation: string) => run(() => hold({ kind: 'generation', generation, rotation: 0 })), [run, hold])

  const stopPlacing = useCallback(() => {
    world?.showGhost(null)
    world?.showHeld(null)
    setPlacing(null)
  }, [world])

  const setTool = useCallback((next: Tool) => {
    stopPlacing()
    setToolState(next)
  }, [stopPlacing])

  const rotate = () => {
    if (placing && !pending) void run(() => hold({ ...placing, rotation: (placing.rotation + 1) % 4 }))
  }

  /** Ungroup or delete the build that is being moved. */
  const changeHeld = (action: 'ungroup' | 'remove') => {
    if (placing?.kind !== 'group' || pending) return
    const { group } = placing
    stopPlacing()
    void run(async () => {
      try {
        if (action === 'ungroup') {
          await ungroup(mapId, group)
          return 'Ungrouped: these are ordinary blocks now'
        }
        await removeGroup(mapId, group)
        return 'Deleted the build'
      } catch (e) {
        throw groupError(e)
      }
    })
  }

  const goTo = (number: number) => {
    if (!history) return
    // The held build may be somewhere else after the jump, or gone.
    if (placing?.kind === 'group') stopPlacing()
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
          if (placing.kind === 'generation') {
            const { changed } = await placeBuild(mapId, placing.generation, corner, placing.rotation)
            return `Placed, ${changed.toLocaleString('en')} blocks changed`
          }
          try {
            await moveGroup(mapId, placing.group, corner, placing.rotation)
          } catch (e) {
            throw groupError(e)
          }
          return `Moved ${placing.group.name}`
        })
        return
      }
      if (tool === 'builds') {
        if (pending) return
        void run(async () => {
          let group: BuildGroup
          try {
            group = await getGroupAt(mapId, hit)
          } catch (e) {
            if (e instanceof ApiError && e.status === 404) return 'Not a placed build. Only builds placed from a chat can be moved'
            throw e
          }
          const holder = world.holderOf(group.id)
          if (holder) return `${holder.name} is moving this build now`
          return hold({ kind: 'group', group, rotation: 0 })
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
  }, [world, tool, block, edit, placing, pending, stopPlacing, run, hold, mapId])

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
      const picked = TOOLS[['Digit1', 'Digit2', 'Digit3', 'Digit4', 'Digit5'].indexOf(e.code)]
      if (picked) setTool(picked)
    }
    window.addEventListener('keydown', onKeyDown)
    return () => window.removeEventListener('keydown', onKeyDown)
  })

  return {
    mapId, tool, setTool, selection, setSelection, block, setBlock,
    placing, startPlacing, stopPlacing, rotate, changeHeld,
    history, undo, redo, goTo, question, answer, edit, pending, message, setMessage, run,
  }
}
