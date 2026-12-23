import * as THREE from 'three'
import type { CameraPose } from '@/lib/saved-cameras'
import { blockIndex, chunkKey, fogRange, shouldKeep, type Chunk, type Columns } from './chunks'
import { Events, type Attention } from './events'
import { FrameMeter, type FrameStats } from './frame-meter'
import { Ghost, type BuildPreview } from './ghost'
import { KeyboardAdapter } from './input/keyboard'
import { PointerAdapter } from './input/pointer'
import { InputState } from './input/state'
import { compilePalette, type TextureRequest } from './mesher/compile'
import type { FromWorker, ToWorker } from './mesher/worker'
import { People, samePose, type Held, type Person } from './people'
import { LoadedChunks } from './published'
import { raycast, type Hit } from './raycast'
import { createSectionMeshes, type LayerKind, type Materials } from './render/geometry'
import { createMaterials, setFog } from './render/materials'
import { createTextureArray, onTexturePackChange } from './render/textures'
import { SelectionBox, type Box, type Vec3 } from './selection'
import { ChunkSocket } from './socket'

export interface WorldSettings {
  /** Blocks per second. */
  speed: number
  /** Chunks around the camera. */
  radius: number
  /** 10 is the default feeling. */
  sensitivity: number
  /** Vertical field of view in degrees. */
  fov: number
  /** Hides the edge of the loaded chunks. */
  fog: boolean
}

export interface DebugInfo extends FrameStats {
  /** Size of the picture in real pixels. */
  canvas: [number, number]
  position: [number, number, number]
  chunk: [number, number, number]
  facing: string
  yaw: number
  pitch: number
  sections: number
  drawCalls: number
  triangles: number
  geometries: number
}

interface Config {
  container: HTMLElement
  map: { palette: string[]; columns: Columns }
  /** A project that is open for editing, or all chunks of a build that nobody can change. */
  source: { mapId: string; token: string } | Chunk[]
  settings: WorldSettings
  /** Where to start, by default above the build. */
  camera: CameraPose | null
}

interface LoadedChunk extends Chunk {
  meshes: THREE.Mesh[]
}

const SKY = new THREE.Color('#8fb7e3')
const RADIANS_PER_PIXEL = 0.00025 // at sensitivity 1
const TARGET_DISTANCE = 100
const REPORT_CAMERA_EVERY = 500 // milliseconds
const SHOW_POSE_EVERY = 100
const VISIT_DISTANCE = 5 // blocks behind the person, so that they are in view
const PICTURE = { width: 960, height: 540 }
const MAX_PITCH = Math.PI / 2 - 0.01

/** The 3D world. It knows nothing about React: the interface listens to its events. */
export class World {
  /** A click on a block, not a drag. One handler is enough, and missed clicks must not be replayed. */
  onClick: ((hit: Hit) => void) | null = null

  private settings: WorldSettings
  private readonly container: HTMLElement
  private palette: string[] = []
  private readonly events = new Events()
  private readonly input = new InputState()
  private readonly scene = new THREE.Scene()
  private readonly camera = new THREE.PerspectiveCamera(70, 1, 0.1, 4000)
  private readonly renderer: THREE.WebGLRenderer
  private readonly keyboard: KeyboardAdapter
  private readonly pointer: PointerAdapter
  private readonly resizeObserver: ResizeObserver
  private readonly worker: Worker
  private readonly socket: ChunkSocket | LoadedChunks
  private readonly outline: THREE.LineSegments<THREE.EdgesGeometry, THREE.LineBasicMaterial>
  private readonly selection = new SelectionBox()
  /** The build that is being moved, where it stands now. */
  private readonly held = new SelectionBox('#4ab8ff')
  private readonly people = new People((people) => {
    if (this.attention && !people.some((p) => p.userId === this.attention!.userId)) this.setAttention(null)
    this.events.emit('people', people)
  })
  private attention: Attention | null = null
  private ghost: Ghost | null = null
  private readonly chunks = new Map<string, LoadedChunk>()
  private textures: THREE.DataArrayTexture | null = null
  private materials: Materials | null = null

  private yaw = 0
  private pitch = 0
  private lastFrame = 0
  private readonly meter: FrameMeter
  private lastPosition = ''
  private lastReport = { time: 0, pose: '' }
  private lastShown: { time: number; pose: CameraPose | null } = { time: 0, pose: null }
  private lastTarget: string | null = null
  private cameraChunk: { cx: number; cz: number } | null = null
  private disposed = false
  /** What the current palette needs, and which load is the newest. */
  private textureRequests: TextureRequest[] = []
  private textureLoads = 0
  private readonly stopPackListener = onTexturePackChange(() => void this.loadTextures(this.textureRequests))

  constructor({ container, map, source, settings, camera }: Config) {
    this.container = container
    this.settings = settings
    this.camera.fov = settings.fov

    this.renderer = new THREE.WebGLRenderer({ antialias: true, powerPreference: 'high-performance' })
    this.renderer.setPixelRatio(Math.min(devicePixelRatio, 2))
    this.meter = new FrameMeter(this.renderer.getContext() as WebGL2RenderingContext)
    const canvas = this.renderer.domElement
    canvas.className = 'block size-full touch-none'
    container.append(canvas)
    this.resizeObserver = new ResizeObserver(() => this.resize())
    this.resizeObserver.observe(container)
    this.resize()

    this.scene.background = SKY
    this.outline = new THREE.LineSegments(
      new THREE.EdgesGeometry(new THREE.BoxGeometry(1.004, 1.004, 1.004)),
      new THREE.LineBasicMaterial({ color: '#000000' }),
    )
    this.outline.visible = false
    this.scene.add(this.outline, this.selection.object, this.held.object, this.people.object)

    this.keyboard = new KeyboardAdapter(this.input)
    this.pointer = new PointerAdapter(
      canvas, this.input,
      (locked) => this.events.emit('pointer_lock', locked),
      () => {
        const hit = this.pick()
        if (hit) this.onClick?.(hit)
      },
    )

    this.worker = new Worker(new URL('./mesher/worker.ts', import.meta.url), { type: 'module' })
    this.worker.onmessage = ({ data }: MessageEvent<FromWorker>) => this.showMesh(data)
    this.setPalette(map.palette)

    if (camera) this.setPose(camera)
    else this.placeCamera(map)
    this.socket = Array.isArray(source)
      ? new LoadedChunks(source, (chunk) => this.loadChunk(chunk))
      : this.connect(source)
    this.renderer.setAnimationLoop(this.tick)
  }

  private connect({ mapId, token }: { mapId: string; token: string }) {
    return new ChunkSocket(mapId, token, {
      onChunk: (chunk) => this.loadChunk(chunk),
      onPalette: (palette) => this.setPalette(palette),
      onEdited: () => this.events.emit('edited'),
      onWallet: () => this.events.emit('wallet'),
      onAccess: () => this.events.emit('access'),
      onQueue: () => this.events.emit('queue'),
      onPeers: (peers) => this.people.update(peers),
      onStatus: (status) => {
        // Sections could become empty while we were offline, and the server does not send empty ones.
        if (status === 'online') this.unloadAll()
        // The server sends everyone again, and while offline we do not know who is there.
        this.people.clear()
        this.events.emit('connection', status)
      },
      onError: (code, message) => this.events.emit('error', code, message),
    })
  }

  subscribe = this.events.subscribe

  lockPointer() {
    void this.pointer.lock()
  }

  /** The build as it is on the screen, without people, selections and the cursor. */
  takePicture(): Promise<Blob> {
    const helpers = [this.outline, this.selection.object, this.held.object, this.people.object, this.ghost?.object]
      .filter((object) => object?.visible) as THREE.Object3D[]
    for (const object of helpers) object.visible = false
    this.renderer.render(this.scene, this.camera)
    for (const object of helpers) object.visible = true

    // The middle of the screen, as much of it as fits the shape of the picture.
    const screen = this.renderer.domElement
    const scale = Math.min(screen.width / PICTURE.width, screen.height / PICTURE.height)
    const width = PICTURE.width * scale
    const height = PICTURE.height * scale
    const picture = document.createElement('canvas')
    picture.width = PICTURE.width
    picture.height = PICTURE.height
    const context = picture.getContext('2d')
    if (!context) return Promise.reject(new Error('Cannot take a picture'))
    context.imageSmoothingQuality = 'high'
    context.drawImage(
      screen, (screen.width - width) / 2, (screen.height - height) / 2, width, height, 0, 0, PICTURE.width, PICTURE.height,
    )
    return new Promise((resolve, reject) => {
      picture.toBlob((blob) => (blob ? resolve(blob) : reject(new Error('Cannot take a picture'))), 'image/jpeg', 0.85)
    })
  }

  /** Goes to a person. The second time follows them, the third time stops. */
  visit(userId: number) {
    const pose = this.people.poseOf(userId)
    if (!pose) return
    if (this.attention?.userId === userId) {
      this.setAttention(this.attention.following ? null : { userId, following: true })
      return
    }
    this.setPose(pose)
    this.camera.rotation.set(this.pitch, this.yaw, 0, 'YXZ')
    this.camera.translateZ(VISIT_DISTANCE)
    this.setAttention({ userId, following: false })
  }

  showSelection(box: Box | null) {
    this.selection.show(box)
  }

  /** Marks the place of the build that is being moved, and tells others that it is taken. */
  showHeld(held: Held | null) {
    this.held.show(held)
    this.socket.showHolding(held)
  }

  /** Who else is moving this build now. */
  holderOf(group: string): Person | null {
    return this.people.holderOf(group)
  }

  /** Shows a build that follows the cursor. */
  showGhost(build: BuildPreview | null) {
    if (this.ghost) {
      this.scene.remove(this.ghost.object)
      this.ghost.dispose()
    }
    this.ghost = build && new Ghost(build)
    if (this.ghost) this.scene.add(this.ghost.object)
  }

  /** Where the ghost would be placed by a click on this cell. */
  ghostCorner(cell: Vec3): Vec3 | null {
    return this.ghost?.cornerAt(cell) ?? null
  }

  configure(settings: WorldSettings) {
    const old = this.settings
    this.settings = settings
    if (settings.fov !== old.fov) {
      this.camera.fov = settings.fov
      this.camera.updateProjectionMatrix()
    }
    this.updateFog()
    if (settings.radius !== old.radius && this.cameraChunk) {
      this.enterChunk(this.cameraChunk.cx, this.cameraChunk.cz)
    }
  }

  debugInfo(): DebugInfo {
    const { x, y, z } = this.camera.position
    // Yaw grows counter-clockwise and 0 looks north.
    const turns = THREE.MathUtils.euclideanModulo(Math.round(-this.yaw / (Math.PI / 2)), 4)
    const yaw = THREE.MathUtils.euclideanModulo(Math.round(THREE.MathUtils.radToDeg(-this.yaw)), 360)
    const { render, memory } = this.renderer.info
    return {
      ...this.meter.read(),
      canvas: [this.renderer.domElement.width, this.renderer.domElement.height],
      position: [x, y, z],
      chunk: [Math.floor(x / 16), Math.floor(y / 16), Math.floor(z / 16)],
      facing: ['north', 'east', 'south', 'west'][turns]!,
      yaw,
      pitch: Math.round(THREE.MathUtils.radToDeg(this.pitch)),
      sections: this.chunks.size,
      drawCalls: render.calls,
      triangles: render.triangles,
      geometries: memory.geometries,
    }
  }

  dispose() {
    this.disposed = true
    this.stopPackListener()
    this.reportCamera()
    this.renderer.setAnimationLoop(null)
    this.meter.dispose()
    this.socket.close()
    this.worker.terminate()
    this.keyboard.destroy()
    this.pointer.destroy()
    this.resizeObserver.disconnect()
    for (const chunk of this.chunks.values()) this.removeMeshes(chunk)
    this.chunks.clear()
    this.showGhost(null)
    this.people.clear()
    this.selection.dispose()
    this.held.dispose()
    this.outline.geometry.dispose()
    this.outline.material.dispose()
    this.textures?.dispose()
    this.materials?.solid.dispose()
    this.materials?.translucent.dispose()
    this.renderer.dispose()
    // Browsers keep only a few WebGL contexts, so free this one right away.
    this.renderer.forceContextLoss()
    this.renderer.domElement.remove()
  }

  private post(message: ToWorker) {
    this.worker.postMessage(message)
  }

  /** New blocks only go to the end of the palette, so existing meshes stay valid. */
  private setPalette(palette: string[]) {
    if (palette.length <= this.palette.length) return
    this.palette = palette
    const { blocks, textures } = compilePalette(palette)
    this.post({ type: 'palette', blocks })
    this.textureRequests = textures
    void this.loadTextures(textures)
  }

  /** The palette only grows, and the pack may change: the newest load wins. Meshes keep their layers. */
  private async loadTextures(requests: TextureRequest[]) {
    const load = ++this.textureLoads
    const textures = await createTextureArray(requests)
    if (this.disposed || load !== this.textureLoads) {
      textures.dispose()
      return
    }
    this.textures?.dispose()
    this.textures = textures
    if (this.materials) {
      for (const material of Object.values(this.materials)) material.uniforms.blocks!.value = textures
      return
    }
    this.materials = createMaterials(textures)
    this.updateFog()
    // Some meshes may have arrived before the textures.
    for (const { meshes } of this.chunks.values()) {
      for (const mesh of meshes) mesh.material = this.materials[mesh.userData.kind as LayerKind]
    }
  }

  private updateFog() {
    if (this.materials) setFog(this.materials, SKY, fogRange(this.settings))
  }

  private resize() {
    const { clientWidth: width, clientHeight: height } = this.container
    if (!width || !height) return
    this.renderer.setSize(width, height, false)
    this.camera.aspect = width / height
    this.camera.updateProjectionMatrix()
  }

  /** Starts above the non-empty column closest to the middle of the build. */
  private placeCamera({ columns }: { columns: Columns }) {
    if (!columns.length) return
    const middle = (values: number[]) => (Math.min(...values) + Math.max(...values)) / 2
    const x = middle(columns.map((c) => c.cx))
    const z = middle(columns.map((c) => c.cz))
    const distance = (c: { cx: number; cz: number }) => (c.cx - x) ** 2 + (c.cz - z) ** 2
    const start = columns.reduce((best, c) => (distance(c) < distance(best) ? c : best))
    this.camera.position.set(start.cx * 16 + 8, start.maxCy * 16 + 24, start.cz * 16 + 15)
    this.pitch = -0.9
  }

  private setPose({ position, yaw, pitch }: CameraPose) {
    this.camera.position.set(...position)
    this.yaw = yaw
    this.pitch = THREE.MathUtils.clamp(pitch, -MAX_PITCH, MAX_PITCH)
  }

  private pose(): CameraPose {
    return { position: this.camera.position.toArray(), yaw: this.yaw, pitch: this.pitch }
  }

  private setAttention(attention: Attention | null) {
    if (attention === this.attention) return
    this.attention = attention
    this.events.emit('attention', attention)
  }

  private showPose(time: number) {
    if (time - this.lastShown.time < SHOW_POSE_EVERY) return
    const pose = this.pose()
    if (this.lastShown.pose && samePose(pose, this.lastShown.pose)) return
    this.lastShown = { time, pose }
    this.socket.showPose(pose)
  }

  private reportCamera() {
    const pose = this.pose()
    const key = JSON.stringify(pose)
    if (key === this.lastReport.pose) return
    this.lastReport.pose = key
    this.events.emit('camera', pose)
  }

  private loadChunk(chunk: Chunk) {
    // It may have been sent before the server learned that the camera moved away.
    if (!this.cameraChunk || !shouldKeep(chunk.pos, this.cameraChunk, this.settings.radius)) return
    const key = chunkKey(chunk.pos)
    if (chunk.data.every((id) => id === 0)) {
      const old = this.chunks.get(key)
      if (old) this.unload(key, old)
      return
    }
    this.chunks.set(key, { ...chunk, meshes: this.chunks.get(key)?.meshes ?? [] })
    this.post({ type: 'load', ...chunk })
  }

  private unload(key: string, chunk: LoadedChunk) {
    this.removeMeshes(chunk)
    this.chunks.delete(key)
    this.post({ type: 'unload', pos: chunk.pos })
  }

  private unloadAll() {
    for (const [key, chunk] of this.chunks) this.unload(key, chunk)
  }

  private removeMeshes(chunk: LoadedChunk) {
    for (const mesh of chunk.meshes) {
      this.scene.remove(mesh)
      mesh.geometry.dispose()
    }
    chunk.meshes = []
  }

  private showMesh({ pos, mesh }: FromWorker) {
    const chunk = this.chunks.get(chunkKey(pos))
    if (!chunk) return // unloaded while the worker was busy
    this.removeMeshes(chunk)
    const corner = new THREE.Vector3(pos.cx * 16, pos.cy * 16, pos.cz * 16)
    chunk.meshes = createSectionMeshes(mesh, corner, this.materials)
    if (chunk.meshes.length) this.scene.add(...chunk.meshes)
  }

  private tick = (time: number) => {
    // After a pause, such as a hidden tab, the camera must not jump.
    const delta = Math.min((time - this.lastFrame) / 1000, 0.1)
    this.lastFrame = time
    this.meter.begin()
    this.people.animate(delta, this.camera.position)
    this.moveCamera(delta)
    this.showPose(time)
    if (time - this.lastReport.time >= REPORT_CAMERA_EVERY) {
      this.lastReport.time = time
      this.reportCamera()
    }
    this.updateTarget()
    if (this.materials) this.renderer.render(this.scene, this.camera)
    this.meter.end()
  }

  private moveCamera(delta: number) {
    const { look, move } = this.input
    if (look.x || look.y || move.x || move.y || move.z) this.setAttention(null)
    if (this.attention?.following) this.setPose(this.people.poseOf(this.attention.userId)!)
    const sensitivity = this.settings.sensitivity * RADIANS_PER_PIXEL
    this.yaw -= look.x * sensitivity
    this.pitch = THREE.MathUtils.clamp(this.pitch - look.y * sensitivity, -MAX_PITCH, MAX_PITCH)
    look.x = look.y = 0
    this.camera.rotation.set(this.pitch, this.yaw, 0, 'YXZ')

    // Forward ignores the pitch: looking down does not make the camera sink.
    const direction = new THREE.Vector3(move.x, 0, -move.z).normalize()
    direction.applyAxisAngle(THREE.Object3D.DEFAULT_UP, this.yaw).setY(move.y)
    this.camera.position.addScaledVector(direction, this.settings.speed * delta)
    this.camera.updateMatrixWorld()

    const x = Math.floor(this.camera.position.x)
    const y = Math.floor(this.camera.position.y)
    const z = Math.floor(this.camera.position.z)
    const position = `${x},${y},${z}`
    if (position === this.lastPosition) return
    this.lastPosition = position
    const cx = x >> 4
    const cz = z >> 4
    if (cx !== this.cameraChunk?.cx || cz !== this.cameraChunk.cz) this.enterChunk(cx, cz)
  }

  private enterChunk(cx: number, cz: number) {
    this.cameraChunk = { cx, cz }
    for (const [key, chunk] of this.chunks) {
      if (shouldKeep(chunk.pos, this.cameraChunk, this.settings.radius)) continue
      this.unload(key, chunk)
    }
    this.socket.moveTo({ cx, cz, radius: this.settings.radius })
  }

  private blockAt(x: number, y: number, z: number): number {
    const chunk = this.chunks.get(chunkKey({ cx: x >> 4, cy: y >> 4, cz: z >> 4 }))
    return chunk ? chunk.data[blockIndex(x, y, z)]! : 0
  }

  /** The block under the cursor, or in the middle of the screen while the pointer is locked. */
  private pick(): Hit | null {
    const { pointer } = this.input
    if (!pointer) return null
    const direction = new THREE.Vector3(pointer.x, pointer.y, 0.5)
      .unproject(this.camera).sub(this.camera.position).normalize()
    return raycast(
      this.camera.position.toArray(), direction.toArray(), TARGET_DISTANCE,
      (x, y, z) => this.blockAt(x, y, z) !== 0,
    )
  }

  private updateTarget() {
    const target = this.pick()
    const hit = target?.block ?? null
    this.ghost?.moveTo(target?.before ?? null)
    this.outline.visible = hit !== null
    if (hit) this.outline.position.set(hit[0] + 0.5, hit[1] + 0.5, hit[2] + 0.5)
    const key = hit ? (this.palette[this.blockAt(...hit)] ?? null) : null
    if (key !== this.lastTarget) {
      this.lastTarget = key
      this.events.emit('target', key)
    }
  }
}
