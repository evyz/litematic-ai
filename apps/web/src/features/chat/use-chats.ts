import { useCallback, useEffect, useRef, useState } from 'react'
import {
  cancelGeneration, continueChat, createChat, getChat, getQueue, listChats, reorderQueue,
  type Chat, type ChatDetails, type Queue,
} from '@/lib/api'
import { useWallet } from '../wallet/wallet'
import type { World } from '@/world/world'

export type Chats = ReturnType<typeof useChats>

/** Chats of one project and the user's requests in all projects. The server tells when to ask again. */
export function useChats(world: World | null, mapId: string) {
  const wallet = useWallet(world)
  const [chats, setChats] = useState<Chat[] | null>(null)
  const [queue, setQueue] = useState<Queue>({ online: true, jobs: [] })
  const [openId, setOpenId] = useState<string | null>(null)
  const [open, setOpen] = useState<ChatDetails | null>(null)
  const [error, setError] = useState<string | null>(null)
  const [sending, setSending] = useState(false)
  const requests = useRef(0)

  const refresh = useCallback(async () => {
    const request = ++requests.current
    try {
      const [nextChats, nextQueue, nextOpen] = await Promise.all([
        listChats(mapId), getQueue(), openId ? getChat(openId) : null,
      ])
      if (request !== requests.current) return // a later request knows better
      setChats(nextChats)
      setQueue(nextQueue)
      setOpen(nextOpen)
    } catch (e) {
      if (request === requests.current) setError((e as Error).message)
    }
  }, [mapId, openId])

  useEffect(() => {
    void refresh()
    const unsubscribe = [
      world?.subscribe('queue', () => void refresh()),
      // Something could have finished while we were offline.
      world?.subscribe('connection', (status) => {
        if (status === 'online') void refresh()
      }),
    ]
    return () => unsubscribe.forEach((stop) => stop?.())
  }, [world, refresh])

  const run = async (action: () => Promise<unknown>) => {
    setError(null)
    try {
      await action()
      await refresh()
      return true
    } catch (e) {
      setError((e as Error).message)
      return false
    }
  }

  const select = (id: string | null) => {
    setError(null)
    setOpen(null)
    setOpenId(id)
  }

  /** Starts a new chat if none is open. */
  const send = async (prompt: string) => {
    setSending(true)
    const ok = await run(async () => {
      if (openId) await continueChat(openId, prompt)
      else select((await createChat(mapId, prompt)).id)
    })
    setSending(false)
    return ok
  }

  const cancel = (id: string) => run(() => cancelGeneration(id))

  /** Swaps a waiting request with the user's previous or next one. */
  const move = (id: string, by: -1 | 1) => {
    const waiting = queue.jobs.filter((j) => j.status === 'queued')
    const from = waiting.findIndex((j) => j.id === id)
    const ids = waiting.map((j) => j.id)
    if (from < 0 || !ids[from + by]) return
    ids[from] = ids[from + by]!
    ids[from + by] = id
    void run(() => reorderQueue(ids))
  }

  return { wallet, chats, queue, openId, open, error, sending, select, send, cancel, move }
}
