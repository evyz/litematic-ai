import { parseChunkFrame, type Chunk } from './chunks'
import type { CameraPose } from '@/lib/saved-cameras'
import type { ConnectionStatus } from './events'
import type { Held, Peer } from './people'

export interface CameraChunk {
  cx: number
  cz: number
  radius: number
}

type ServerMessage =
  | { type: 'palette'; palette: string[] }
  | { type: 'edited' }
  | { type: 'wallet' }
  | { type: 'access' }
  | { type: 'queue' }
  | { type: 'peers'; peers: Peer[] }
  | { type: 'error'; code: string; message: string }

interface Handlers {
  onChunk: (chunk: Chunk) => void
  onPalette: (palette: string[]) => void
  onEdited: () => void
  onWallet: () => void
  onAccess: () => void
  onQueue: () => void
  onPeers: (peers: Peer[]) => void
  onStatus: (status: ConnectionStatus) => void
  onError: (code: string, message: string) => void
}

/** Receives chunks around the camera and reconnects when the connection is lost. */
export class ChunkSocket {
  private socket!: WebSocket
  private camera: CameraChunk | null = null
  private pose: CameraPose | null = null
  private holding: Held | null = null
  private retryDelay = 1000
  private retryTimer?: ReturnType<typeof setTimeout>
  private closed = false

  constructor(
    private readonly mapId: string,
    private readonly token: string,
    private readonly handlers: Handlers,
  ) {
    this.connect()
  }

  private connect() {
    const socket = new WebSocket(`${location.origin.replace(/^http/, 'ws')}/ws`)
    this.socket = socket
    socket.binaryType = 'arraybuffer'
    socket.onopen = () => {
      socket.send(JSON.stringify({ type: 'auth', token: this.token }))
      // The server starts from scratch, so after a reconnect it sends everything around again.
      if (this.camera) this.sendCamera(this.camera)
      if (this.pose) this.sendPose(this.pose)
      if (this.holding) this.sendHolding(this.holding)
      this.handlers.onStatus('online')
    }
    socket.onmessage = ({ data }: MessageEvent<ArrayBuffer | string>) => {
      if (this.closed) return
      this.retryDelay = 1000
      if (typeof data !== 'string') {
        this.handlers.onChunk(parseChunkFrame(data))
        return
      }
      const message = JSON.parse(data) as ServerMessage
      if (message.type === 'palette') this.handlers.onPalette(message.palette)
      if (message.type === 'edited') this.handlers.onEdited()
      if (message.type === 'wallet') return this.handlers.onWallet()
      if (message.type === 'access') this.handlers.onAccess()
      if (message.type === 'queue') this.handlers.onQueue()
      if (message.type === 'peers') this.handlers.onPeers(message.peers)
      if (message.type !== 'error') return
      // Trying again will not help here.
      if (message.code === 'unauthorized' || message.code === 'not_found') this.close()
      this.handlers.onError(message.code, message.message)
    }
    socket.onclose = () => {
      if (this.closed) return
      this.handlers.onStatus('offline')
      this.retryTimer = setTimeout(() => this.connect(), this.retryDelay)
      this.retryDelay = Math.min(this.retryDelay * 2, 15_000)
    }
  }

  moveTo(camera: CameraChunk) {
    this.camera = camera
    if (this.socket.readyState === WebSocket.OPEN) this.sendCamera(camera)
  }

  private sendCamera(camera: CameraChunk) {
    this.socket.send(JSON.stringify({ type: 'camera.chunk', mapId: this.mapId, ...camera }))
  }

  /** Shows others where we are. The project must be open already, so call moveTo first. */
  showPose(pose: CameraPose) {
    this.pose = pose
    if (this.socket.readyState === WebSocket.OPEN) this.sendPose(pose)
  }

  private sendPose(pose: CameraPose) {
    this.socket.send(JSON.stringify({ type: 'camera.move', ...pose }))
  }

  /** Tells others which build we are moving, null when we let it go. Goes after the pose. */
  showHolding(holding: Held | null) {
    if (this.holding === holding) return
    this.holding = holding
    if (this.socket.readyState === WebSocket.OPEN) this.sendHolding(holding)
  }

  private sendHolding(holding: Held | null) {
    this.socket.send(JSON.stringify({ type: 'hold', holding }))
  }

  close() {
    this.closed = true
    clearTimeout(this.retryTimer)
    this.socket.close()
  }
}
