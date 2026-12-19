export interface MapSummary {
  id: string
  name: string
  dataVersion: number
  createdAt: string
}

export interface MapDetails extends MapSummary {
  palette: string[]
  /** Non-empty chunk columns and the range of their sections. */
  columns: { cx: number; cz: number; minCy: number; maxCy: number }[]
}

export class ApiError extends Error {
  constructor(readonly status: number, message: string) {
    super(message)
  }
}

const TOKEN_KEY = 'token'
const UNAUTHORIZED = 'unauthorized'

export const getToken = () => localStorage.getItem(TOKEN_KEY)

export function logout() {
  localStorage.removeItem(TOKEN_KEY)
  window.dispatchEvent(new Event(UNAUTHORIZED))
}

/** Calls back when the session has ended, for example because the token expired. */
export function onLogout(callback: () => void) {
  window.addEventListener(UNAUTHORIZED, callback)
  return () => window.removeEventListener(UNAUTHORIZED, callback)
}

async function send(path: string, init: RequestInit = {}): Promise<Response> {
  const token = getToken()
  let response: Response
  try {
    response = await fetch(`/api${path}`, {
      ...init,
      headers: token ? { Authorization: `Bearer ${token}` } : undefined,
    })
  } catch (error) {
    if (init.signal?.aborted) throw error
    throw new ApiError(0, 'Cannot reach the server')
  }
  if (response.ok) return response
  const body: unknown = await response.json().catch(() => null)
  if (response.status === 401 && token) logout()
  const message = (body as { message?: string } | null)?.message
  throw new ApiError(response.status, message ?? `Server error ${response.status}`)
}

async function request<T>(path: string, init?: RequestInit): Promise<T> {
  return (await send(path, init)).json() as Promise<T>
}

const post = <T>(path: string, body?: unknown) =>
  request<T>(path, { method: 'POST', body: body === undefined ? undefined : JSON.stringify(body) })

export async function login(name: string, password: string) {
  const { token } = await post<{ token: string }>('/auth/login', { name, password })
  localStorage.setItem(TOKEN_KEY, token)
}

export const listMaps = (signal: AbortSignal) => request<MapSummary[]>('/maps', { signal })

const mapPath = (id: string) => `/maps/${encodeURIComponent(id)}`

export const getMap = (id: string, signal?: AbortSignal) => request<MapDetails>(mapPath(id), { signal })

export interface BlockCount {
  name: string
  count: number
}

/** Sorted by count. Different states of a block are counted together. */
export const getBlocks = (id: string, signal: AbortSignal) =>
  request<BlockCount[]>(`${mapPath(id)}/blocks`, { signal })

export interface EditRequest {
  type: 'fill' | 'replace'
  /** Opposite corners, both inclusive. */
  from: [number, number, number]
  to: [number, number, number]
  /** For fill. */
  block?: string
  /** For replace. The first matching rule wins. */
  rules?: { from: string; to: string }[]
}

export interface History {
  /** Edits with a bigger number are undone. 0 is the imported file. */
  current: number
  /** Newest first. */
  edits: { number: number; operation: EditRequest; changed: number; createdAt: string }[]
}

export const getHistory = (id: string) => request<History>(`${mapPath(id)}/edits`)

export const applyEdit = (id: string, edit: EditRequest) =>
  post<{ current: number; changed: number }>(`${mapPath(id)}/edits`, edit)

export const goToEdit = (id: string, number: number) => post<{ current: number }>(`${mapPath(id)}/edits/goto`, { number })

export interface Version {
  number: number
  kind: string
  size: number
  createdAt: string
}

export const listVersions = (id: string, signal: AbortSignal) =>
  request<Version[]>(`${mapPath(id)}/versions`, { signal })

export const createVersion = (id: string) => post<Version>(`${mapPath(id)}/versions`)

export const downloadVersion = async (id: string, number: number) =>
  (await send(`${mapPath(id)}/versions/${number}/file`)).blob()

export function createMap(name: string, file: File) {
  const body = new FormData()
  body.append('name', name)
  body.append('file', file)
  return request<MapSummary>('/maps', { method: 'POST', body })
}
