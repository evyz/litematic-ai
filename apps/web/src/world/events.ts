import type { CameraPose } from '@/lib/saved-cameras'
import type { Person } from './people'

export type ConnectionStatus = 'connecting' | 'online' | 'offline'

/** The person whose place we are at, until we move ourselves. */
export interface Attention {
  userId: number
  following: boolean
}

interface WorldEventMap {
  /** Key of the block under the cursor. */
  target: [key: string | null]
  /** The camera has moved or turned. Comes at most twice a second and once at the end. */
  camera: [pose: CameraPose]
  pointer_lock: [locked: boolean]
  connection: [status: ConnectionStatus]
  /** Blocks were changed, maybe in another tab. */
  edited: []
  /** The queue of AI requests has changed. */
  queue: []
  wallet: []
  /** Invites, members or the list of projects may have changed. */
  access: []
  /** Other people who have the project open. */
  people: [people: Person[]]
  attention: [attention: Attention | null]
  error: [code: string, message: string]
}

// subscribe and emit check the types, the storage itself does not need to.
type Callback = (...args: any[]) => void

export class Events {
  private readonly subscriptions = new Map<keyof WorldEventMap, Set<Callback>>()
  private readonly last = new Map<keyof WorldEventMap, unknown[]>()

  /** Calls back right away if the event has already happened. Returns the unsubscribe function. */
  subscribe = <K extends keyof WorldEventMap>(event: K, callback: (...args: WorldEventMap[K]) => void) => {
    const callbacks = this.subscriptions.get(event) ?? new Set()
    this.subscriptions.set(event, callbacks.add(callback))
    const last = this.last.get(event)
    if (last) callback(...(last as WorldEventMap[K]))
    return () => {
      callbacks.delete(callback)
    }
  }

  emit<K extends keyof WorldEventMap>(event: K, ...args: WorldEventMap[K]) {
    this.last.set(event, args)
    this.subscriptions.get(event)?.forEach((callback) => callback(...args))
  }
}
