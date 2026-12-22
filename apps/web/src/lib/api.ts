import type { Columns } from '@/world/chunks'
import type { BuildPreview } from '@/world/ghost'
import { parsePublishedWorld } from '@/world/published'
import { clearCameras } from './saved-cameras'

export interface MapSummary {
  id: string
  name: string
  dataVersion: number
  createdAt: string
  /** Name of the owner. */
  owner: string
  mine: boolean
}

export interface MapDetails extends MapSummary {
  palette: string[]
  columns: Columns
  /** The published build this project was copied from. It may be unpublished already. */
  origin?: { id: number; title: string; author: string; published: boolean }
}

export class ApiError extends Error {
  constructor(readonly status: number, message: string) {
    super(message)
  }
}

const TOKEN_KEY = 'token'
const UNAUTHORIZED = 'unauthorized'

export const getToken = () => localStorage.getItem(TOKEN_KEY)

/** Forgets the session in this browser. */
export function endSession() {
  localStorage.removeItem(TOKEN_KEY)
  clearCameras()
  window.dispatchEvent(new Event(UNAUTHORIZED))
}

/** Also ends the session on the server. If it cannot be reached, the user leaves anyway. */
export function logout() {
  const headers = { Authorization: `Bearer ${getToken()}` }
  fetch('/api/auth/logout', { method: 'POST', headers, keepalive: true }).catch(() => {})
  endSession()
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
  if (response.status === 401 && token) endSession()
  // nginx answers a too large upload by itself, without JSON.
  const message = (body as { message?: string } | null)?.message ?? (response.status === 413 ? 'The file is too large' : undefined)
  throw new ApiError(response.status, message ?? `Server error ${response.status}`)
}

async function request<T>(path: string, init?: RequestInit): Promise<T> {
  const response = await send(path, init)
  return (response.status === 204 ? undefined : await response.json()) as T
}

const post = <T>(path: string, body?: unknown) =>
  request<T>(path, { method: 'POST', body: body === undefined ? undefined : JSON.stringify(body) })

export async function login(name: string, password: string) {
  const { token } = await post<{ token: string }>('/auth/login', { name, password })
  localStorage.setItem(TOKEN_KEY, token)
}

/** Creates an account and logs in. */
export async function register(name: string, email: string, password: string) {
  const { token } = await post<{ token: string }>('/auth/register', { name, email, password })
  localStorage.setItem(TOKEN_KEY, token)
}

export const listMaps = () => request<MapSummary[]>('/maps')

const mapPath = (id: string) => `/maps/${encodeURIComponent(id)}`

export const getMap = (id: string, signal?: AbortSignal) => request<MapDetails>(mapPath(id), { signal })

/** Only for the owner. */
export const renameMap = (id: string, name: string) =>
  request<void>(mapPath(id), { method: 'PATCH', body: JSON.stringify({ name }) })

/** Only for the owner. */
export const deleteMap = (id: string) => request<void>(mapPath(id), { method: 'DELETE' })

export interface BlockCount {
  name: string
  count: number
}

/** Sorted by count. Different states of a block are counted together. */
export const getBlocks = (id: string, signal: AbortSignal) =>
  request<BlockCount[]>(`${mapPath(id)}/blocks`, { signal })

export interface EditRequest {
  /** The last three are about a placed build and come only from the history. */
  type: 'fill' | 'replace' | 'place' | 'move' | 'ungroup' | 'remove'
  /** Opposite corners, both inclusive. */
  from: [number, number, number]
  to: [number, number, number]
  /** For fill. */
  block?: string
  /** For replace. The first matching rule wins. */
  rules?: { from: string; to: string }[]
  /** Only in the history: the name of a build. */
  name?: string
}

export interface History {
  /** Edits with a bigger number are undone. 0 is the imported file. */
  current: number
  /** Changes with every edit, undo and redo. */
  revision: number
  /** Newest first. */
  edits: HistoryEdit[]
}

export interface HistoryEdit {
  number: number
  operation: EditRequest
  changed: number
  createdAt: string
  author: string
  mine: boolean
}

export const getHistory = (id: string) => request<History>(`${mapPath(id)}/edits`)

export const applyEdit = (id: string, edit: EditRequest) =>
  post<{ current: number; changed: number }>(`${mapPath(id)}/edits`, edit)

/** Fails if somebody has changed the project since this revision. */
export const goToEdit = (id: string, number: number, revision: number) =>
  post<{ current: number }>(`${mapPath(id)}/edits/goto`, { number, revision })

export interface Version {
  number: number
  kind: string
  size: number
  createdAt: string
  /** Set while everyone can see this version. */
  publicationId?: number
}

export const listVersions = (id: string, signal: AbortSignal) =>
  request<Version[]>(`${mapPath(id)}/versions`, { signal })

export const createVersion = (id: string) => post<Version>(`${mapPath(id)}/versions`)

export const downloadVersion = async (id: string, number: number) =>
  (await send(`${mapPath(id)}/versions/${number}/file`)).blob()

/** A version of a project that everyone can see and copy. */
export interface Publication {
  id: number
  title: string
  description: string
  width: number
  height: number
  length: number
  blocks: number
  createdAt: string
  author: string
  hasPreview: boolean
  mine: boolean
}

const publicationPath = (id: number | string) => `/publications/${encodeURIComponent(id)}`

/** Only for the owner of the project. */
export function publish(mapId: string, version: number, title: string, description: string, picture: Blob | null) {
  const body = new FormData()
  body.append('title', title)
  body.append('description', description)
  if (picture) body.append('preview', picture)
  return request<Publication>(`${mapPath(mapId)}/versions/${version}/publish`, { method: 'POST', body })
}

/** The newest first. The next page starts before the last id. */
export function listPublications(author: string | undefined, before: number | undefined, signal?: AbortSignal) {
  const query = new URLSearchParams()
  if (author !== undefined) query.set('author', author)
  if (before !== undefined) query.set('before', String(before))
  return request<{ publications: Publication[]; hasMore: boolean }>(`/publications?${query}`, { signal })
}

export const getPublication = (id: string, signal?: AbortSignal) =>
  request<Publication>(publicationPath(id), { signal })

export const getPublishedWorld = async (id: string, signal?: AbortSignal) =>
  parsePublishedWorld(await (await send(`${publicationPath(id)}/world`, { signal })).arrayBuffer())

export const getPicture = async (id: number, signal?: AbortSignal) =>
  (await send(`${publicationPath(id)}/preview`, { signal })).blob()

export const downloadPublication = async (id: number) => (await send(`${publicationPath(id)}/file`)).blob()

/** Creates an own project and returns its id. */
export const copyPublication = (id: number) => post<{ id: string }>(`${publicationPath(id)}/copy`)

/** Only for the author. */
export const unpublish = (id: number) => request<void>(publicationPath(id), { method: 'DELETE' })

export function createMap(name: string, file: File) {
  const body = new FormData()
  body.append('name', name)
  body.append('file', file)
  return request<MapSummary>('/maps', { method: 'POST', body })
}

export interface Chat {
  id: string
  title: string
  updatedAt: string
  /** Only the author can write, others can place the builds. */
  author: string
  mine: boolean
}

export interface Generation {
  id: string
  prompt: string
  status: 'queued' | 'running' | 'done' | 'failed' | 'canceled'
  error: string
  model: string
  inputTokens: number
  outputTokens: number
  attempts: number
  /** The author's rating of a finished build: 1 good, -1 bad, 0 none. */
  rating: -1 | 0 | 1
  startedAt: string | null
  finishedAt: string | null
}

export interface ChatDetails extends Chat {
  generations: Generation[]
}

export interface Job {
  id: string
  chatId: string
  mapId: string
  mapName: string
  prompt: string
  status: 'queued' | 'running'
  /** Requests of all users that go earlier. */
  ahead: number
}

export interface Queue {
  /** Whether the AI service and its model are running. */
  online: boolean
  /** Only the user's own requests, in the order they will run. */
  jobs: Job[]
}

export const listChats = (mapId: string) => request<Chat[]>(`${mapPath(mapId)}/chats`)
export const createChat = (mapId: string, prompt: string) => post<Chat>(`${mapPath(mapId)}/chats`, { prompt })
export const getChat = (id: string) => request<ChatDetails>(`/chats/${id}`)
/** Only for the author. Paid requests stay in the wallet history. */
export const deleteChat = (id: string) => request<void>(`/chats/${id}`, { method: 'DELETE' })
export const continueChat = (id: string, prompt: string) => post<void>(`/chats/${id}/generations`, { prompt })
export const cancelGeneration = (id: string) => post<void>(`/generations/${id}/cancel`)
export const rateGeneration = (id: string, rating: -1 | 0 | 1) =>
  request<void>(`/generations/${id}/rating`, { method: 'PUT', body: JSON.stringify({ rating }) })
export const getQueue = () => request<Queue>('/queue')
export const reorderQueue = (ids: string[]) =>
  request<void>('/queue', { method: 'PUT', body: JSON.stringify({ ids }) })

export const getBuild = (id: string, rotation: number, signal?: AbortSignal) =>
  request<BuildPreview>(`/generations/${id}/blocks?rotation=${rotation}`, { signal })

export const placeBuild = (mapId: string, generation: string, at: [number, number, number], rotation: number) =>
  post<{ changed: number }>(`${mapPath(mapId)}/place`, { generation, at, rotation })

/** A build placed from a chat. It can be moved as a whole. */
export interface BuildGroup {
  id: string
  name: string
  /** Changes after every move: a request with an old one gets 409. */
  placement: string
  /** The smallest corner and the size. */
  x: number
  y: number
  z: number
  sx: number
  sy: number
  sz: number
}

const groupPath = (mapId: string, group: string) => `${mapPath(mapId)}/groups/${encodeURIComponent(group)}`

/** 404 if no build owns the block at this place. */
export const getGroupAt = (mapId: string, [x, y, z]: [number, number, number]) =>
  request<BuildGroup>(`${mapPath(mapId)}/groups/at?x=${x}&y=${y}&z=${z}`)

export const getGroupBlocks = (mapId: string, group: string, rotation: number) =>
  request<BuildPreview>(`${groupPath(mapId, group)}/blocks?rotation=${rotation}`)

/** Turns the build clockwise rotation times and puts its corner to at. */
export const moveGroup = (mapId: string, { id, placement }: BuildGroup, at: [number, number, number], rotation: number) =>
  post<{ changed: number }>(`${groupPath(mapId, id)}/move`, { placement, at, rotation })

/** Makes the blocks of the build ordinary ones. */
export const ungroup = (mapId: string, { id, placement }: BuildGroup) =>
  post<{ changed: number }>(`${groupPath(mapId, id)}/ungroup`, { placement })

/** Deletes the build, what was under it comes back. */
export const removeGroup = (mapId: string, { id, placement }: BuildGroup) =>
  post<{ changed: number }>(`${groupPath(mapId, id)}/remove`, { placement })

export interface Wallet {
  balance: number
  reserved: number
  topUpEnabled: boolean
  name: string
  added: number
  spent: number
  hasMore: boolean
  entries: WalletEntry[]
}

export interface WalletEntry {
  id: string
  prompt?: string
  project?: string
  inputTokens: number
  outputTokens: number
  kind: 'topup' | 'welcome' | 'generation'
  tokens: number
  balanceAfter: number
  createdAt: string
}

/** All of it, only top-ups and welcome tokens, or only spending. */
export type WalletHistory = '' | 'credits' | 'spending'

export const getWallet = (before?: string, history: WalletHistory = '') => {
  const query = new URLSearchParams()
  if (before) query.set('before', before)
  if (history) query.set('history', history)
  return request<Wallet>(`/wallet${query.size ? '?' + query : ''}`)
}
/** Credits the user has not seen in the notifications yet, newest first. */
export const listCredits = () => request<WalletEntry[]>('/wallet/credits')
export const seeCredits = (upTo: string) => post<void>('/wallet/credits/seen', { upTo })
export const entryTitle = (entry: WalletEntry) =>
  entry.kind === 'topup' ? 'Top up' : entry.kind === 'welcome' ? 'Welcome tokens' : 'Generation'
export const createPayment = () => post<{ url: string }>('/wallet/payments')

export interface DaySpending {
  /** YYYY-MM-DD in the time zone of the request. */
  day: string
  tokens: number
}

export const getSpending = (zone: string, signal: AbortSignal) =>
  request<DaySpending[]>('/wallet/spending?zone=' + encodeURIComponent(zone), { signal })

export interface Settings {
  /** Others see the spent tokens on the profile. */
  showSpending: boolean
  /** The chosen texture pack, null for the bundled textures. */
  texturePack: string | null
}

export const getSettings = () => request<Settings>('/settings')

export interface TexturePackSummary {
  id: string
  name: string
  description: string
  /** Width of most textures: 16 for the game, 32 for a 32x pack. */
  resolution: number
  count: number
  /** Bytes of the textures. */
  size: number
  hasIcon: boolean
  createdAt: string
  author: string
  mine: boolean
  /** Null while only the author sees the pack. */
  publishedAt: string | null
}

export interface TexturePackDetails extends TexturePackSummary {
  /** Full names like minecraft:stone. */
  textures: string[]
}

export const listTexturePacks = () => request<TexturePackSummary[]>('/packs')
export const getTexturePack = (id: string) => request<TexturePackDetails>(`/packs/${encodeURIComponent(id)}`)
export const deleteTexturePack = (id: string) => request<void>(`/packs/${encodeURIComponent(id)}`, { method: 'DELETE' })
export const chooseTexturePack = (id: string | null) =>
  request<void>('/settings/texture-pack', { method: 'PUT', body: JSON.stringify({ id }) })
/** Published packs of everyone or of one author. next is the cursor of the next page, 0 at the end. */
export function listPublishedPacks(author: string | undefined, before: number | undefined, signal?: AbortSignal) {
  const query = new URLSearchParams()
  if (author) query.set('author', author)
  if (before) query.set('before', String(before))
  return request<{ packs: TexturePackSummary[]; next: number }>(`/community/packs?${query}`, { signal })
}
/** rights: the author confirms they may share the pictures. */
export const publishTexturePack = (id: string, rights: boolean) =>
  request<TexturePackSummary>(`/packs/${encodeURIComponent(id)}/publish`, { method: 'POST', body: JSON.stringify({ rights }) })
export const unpublishTexturePack = (id: string) =>
  request<void>(`/packs/${encodeURIComponent(id)}/publish`, { method: 'DELETE' })
export const texturePackIcon = (id: string) => `/api/packs/${encodeURIComponent(id)}/icon`
export const textureUrl = (id: string, name: string) => {
  const [namespace, texture] = name.split(':')
  return `/api/packs/${encodeURIComponent(id)}/textures/${namespace}/${texture}.png`
}

/** A resource pack .zip or the .jar of the game. */
export function uploadTexturePack(file: File) {
  const body = new FormData()
  body.append('file', file)
  return request<TexturePackSummary>('/packs', { method: 'POST', body })
}
export const saveSettings = (settings: Settings) =>
  request<Settings>('/settings', { method: 'PUT', body: JSON.stringify(settings) })

/** What anybody sees about a user: never the balance or the history. */
export interface PublicProfile {
  name: string
  showSpending: boolean
  spent?: number
  days?: DaySpending[]
}

export const getProfile = (name: string, zone: string, signal: AbortSignal) =>
  request<PublicProfile>(`/users/${encodeURIComponent(name)}?zone=${encodeURIComponent(zone)}`, { signal })

/** Days of spending are counted in the time zone of the browser. */
export const timeZone = () => Intl.DateTimeFormat().resolvedOptions().timeZone

export interface Members {
  /** Id of the user who asks. */
  me: number
  members: { id: number; name: string; owner: boolean }[]
  /** Only for the owner. */
  invites: { id: string; name: string; expiresAt: string }[]
}

export interface Invite {
  id: string
  mapId: string
  mapName: string
  owner: string
  expiresAt: string
}

export const getMembers = (mapId: string) => request<Members>(`${mapPath(mapId)}/members`)
export const invite = (mapId: string, name: string) => post<void>(`${mapPath(mapId)}/invites`, { name })
export const revokeInvite = (mapId: string, id: string) =>
  request<void>(`${mapPath(mapId)}/invites/${id}`, { method: 'DELETE' })
/** The owner removes an editor, or an editor leaves. */
export const removeMember = (mapId: string, userId: number) =>
  request<void>(`${mapPath(mapId)}/members/${userId}`, { method: 'DELETE' })

export const listInvites = () => request<Invite[]>('/invites')
export const acceptInvite = (id: string) => post<{ mapId: string }>(`/invites/${id}/accept`)
export const declineInvite = (id: string) => post<{ mapId: string }>(`/invites/${id}/decline`)
