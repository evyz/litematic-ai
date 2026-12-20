import { useEffect, useRef, useState } from 'react'
import { Button } from '@/components/ui/button'
import { Dialog, DialogContent, DialogTitle, DialogTrigger } from '@/components/ui/dialog'
import { EyeIcon, LoaderCircleIcon } from 'lucide-react'
import * as THREE from 'three'
import { getBuild } from '@/lib/api'
import { Ghost } from '@/world/ghost'
import { Hint } from '@/components/hint'

// Reuse the renderer across previews without running an animation loop.
let renderer: THREE.WebGLRenderer | undefined

function draw(build: Ghost, canvas: HTMLCanvasElement) {
  const scene = new THREE.Scene()
  build.showPreview()
  scene.add(build.object)
  scene.updateMatrixWorld()

  const camera = new THREE.OrthographicCamera(-1, 1, 1, -1, 0.1, 500)
  camera.position.set(128, 128, 128)
  camera.lookAt(0, 0, 0)
  camera.updateMatrixWorld()

  // Fit the projected vertices, including thin or asymmetric builds.
  const bounds = new THREE.Box2()
  const point = new THREE.Vector3()
  const projected = new THREE.Vector2()
  const transform = new THREE.Matrix4()
  scene.traverseVisible(object => {
    if (!(object instanceof THREE.Mesh)) return
    transform.multiplyMatrices(camera.matrixWorldInverse, object.matrixWorld)
    const positions = object.geometry.getAttribute('position')
    for (let i = 0; i < positions.count; i++) {
      point.fromBufferAttribute(positions, i).applyMatrix4(transform)
      bounds.expandByPoint(projected.set(point.x, point.y))
    }
  })
  if (bounds.isEmpty()) throw new Error('Empty build')
  const center = bounds.getCenter(new THREE.Vector2())
  const size = bounds.getSize(new THREE.Vector2())
  const aspect = canvas.width / canvas.height
  const halfHeight = Math.max(size.y, size.x / aspect) * 0.56
  camera.left = center.x - halfHeight * aspect
  camera.right = center.x + halfHeight * aspect
  camera.top = center.y + halfHeight
  camera.bottom = center.y - halfHeight
  camera.updateProjectionMatrix()

  renderer ??= new THREE.WebGLRenderer({ alpha: true, antialias: true })
  renderer.setSize(canvas.width, canvas.height, false)
  renderer.render(scene, camera)
  const context = canvas.getContext('2d')
  if (!context) throw new Error('Canvas unavailable')
  context.drawImage(renderer.domElement, 0, 0)
}

async function renderPreview(id: string, canvas: HTMLCanvasElement, signal: AbortSignal) {
  const data = await getBuild(id, 0, signal)
  signal.throwIfAborted()
  const build = new Ghost(data)
  try {
    await build.ready
    signal.throwIfAborted()
    draw(build, canvas)
  } finally {
    build.dispose()
  }
}

export function BuildPreviewDialog({ id }: { id: string }) {
  return (
    <Dialog>
      <Hint text="Preview build">
        <DialogTrigger asChild>
          <Button size="icon-sm" variant="outline" aria-label="Preview build">
            <EyeIcon />
          </Button>
        </DialogTrigger>
      </Hint>
      <DialogContent aria-describedby={undefined} className="sm:max-w-xl">
        <DialogTitle className="sr-only">Build preview</DialogTitle>
        <BuildPreview id={id} />
      </DialogContent>
    </Dialog>
  )
}

function BuildPreview({ id }: { id: string }) {
  const ref = useRef<HTMLCanvasElement>(null)
  const [state, setState] = useState<'loading' | 'ready' | 'failed'>('loading')
  useEffect(() => {
    if (state !== 'loading') return
    const canvas = ref.current!
    const controller = new AbortController()
    renderPreview(id, canvas, controller.signal).then(
      () => { if (!controller.signal.aborted) setState('ready') },
      () => { if (!controller.signal.aborted) setState('failed') },
    )
    return () => controller.abort()
  }, [id, state])

  return (
    <div className="relative mx-auto grid aspect-square w-full max-w-[75dvh] place-items-center overflow-hidden rounded-lg border bg-gradient-to-b from-muted/40 to-muted">
      <canvas ref={ref} width={1080} height={1080} className="absolute inset-0 h-full w-full" role="img" aria-label="Isometric build preview" />
      {state === 'loading' && <LoaderCircleIcon className="size-4 animate-spin text-muted-foreground" />}
      {state === 'failed' && (
        <button className="relative text-xs underline" onClick={() => setState('loading')}>Retry preview</button>
      )}
    </div>
  )
}
