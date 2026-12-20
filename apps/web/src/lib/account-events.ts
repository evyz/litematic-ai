import { endSession, getToken } from './api'

type AccountEvent = 'wallet' | 'access'

const listeners = new Map<AccountEvent, Set<() => void>>([['wallet', new Set()], ['access', new Set()]])
let socket: WebSocket | null = null
let retryTimer: ReturnType<typeof setTimeout> | undefined
let retryDelay = 1000

/**
 * News about the account on pages without the 3D world, which has its own connection.
 * All listeners share one WebSocket, it is open while somebody listens.
 */
export function onAccountEvent(event: AccountEvent, callback: () => void) {
  listeners.get(event)!.add(callback)
  if (!socket) connect()
  return () => {
    listeners.get(event)!.delete(callback)
    if ([...listeners.values()].some((callbacks) => callbacks.size)) return
    clearTimeout(retryTimer)
    const old = socket
    socket = null // tells onclose not to reconnect
    old?.close()
  }
}

function connect() {
  const current = new WebSocket(`${location.origin.replace(/^http/, 'ws')}/ws`)
  let greeted = false
  socket = current
  current.onopen = () => current.send(JSON.stringify({ type: 'auth', token: getToken() }))
  current.onmessage = ({ data }: MessageEvent<string>) => {
    if (socket !== current) return
    const message = JSON.parse(data) as { type: string; code?: string }
    if (message.type === 'error' && message.code === 'unauthorized') return endSession()
    retryDelay = 1000
    // The first message means that we are connected. Anything could have happened before it.
    const events = greeted ? [message.type as AccountEvent] : [...listeners.keys()]
    greeted = true
    for (const event of events) listeners.get(event)?.forEach((callback) => callback())
  }
  current.onclose = () => {
    if (socket !== current) return
    retryTimer = setTimeout(connect, retryDelay)
    retryDelay = Math.min(retryDelay * 2, 15_000)
  }
}
