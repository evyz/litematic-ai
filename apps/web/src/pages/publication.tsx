import { useEffect, useRef, useState } from 'react'
import { cn } from 'cn'
import { ArrowLeftIcon, CopyIcon, DownloadIcon, MousePointer2Icon } from 'lucide-react'
import { Link, useNavigate, useParams } from 'react-router'
import { Hint } from '@/components/hint'
import { Alert, AlertDescription } from '@/components/ui/alert'
import { Button } from '@/components/ui/button'
import { AuthorLink, describeSize } from '@/features/community/publications'
import { UnpublishDialog } from '@/features/community/unpublish-dialog'
import { DebugWindow } from '@/features/debug-window'
import { Crosshair, Info, panel } from '@/features/viewer-overlay'
import { loadSettings, SettingsPopover, showWhole, useViewerSettings } from '@/features/viewer-settings'
import {
  ApiError, copyPublication, downloadPublication, getPublication, getPublishedWorld, type Publication,
} from '@/lib/api'
import { saveFile } from '@/lib/save-file'
import { overview } from '@/world/chunks'
import type { PublishedWorld } from '@/world/published'
import { World } from '@/world/world'

// About a million triangles. Bigger builds are shown around the camera, like projects.
const MAX_WHOLE_SECTIONS = 2000

const date = new Intl.DateTimeFormat('en', { dateStyle: 'medium' })

/** A published build: anybody can fly around it, nobody can change it. */
export default function PublicationPage() {
  const { id = '' } = useParams()
  const [loaded, setLoaded] = useState<{ publication: Publication; build: PublishedWorld } | null>(null)
  const [error, setError] = useState<string | null>(null)

  useEffect(() => {
    const abort = new AbortController()
    setLoaded(null)
    setError(null)
    Promise.all([getPublication(id, abort.signal), getPublishedWorld(id, abort.signal)]).then(
      ([publication, build]) => setLoaded({ publication, build }),
      (e: Error) => {
        if (abort.signal.aborted) return
        setError(e instanceof ApiError && e.status === 404 ? 'This build is not published' : e.message)
      },
    )
    return () => abort.abort()
  }, [id])

  if (loaded && !error) return <Viewer key={loaded.publication.id} {...loaded} onError={setError} />
  return (
    <main className="mx-auto grid min-h-dvh max-w-sm content-center gap-4 p-4">
      {error ? (
        <>
          <Alert variant="destructive">
            <AlertDescription>{error}</AlertDescription>
          </Alert>
          <Button asChild variant="outline"><Link to="/community">Back to the community</Link></Button>
        </>
      ) : (
        <p className="text-center text-muted-foreground">Opening the build…</p>
      )}
    </main>
  )
}

interface ViewerProps {
  publication: Publication
  build: PublishedWorld
  onError: (message: string) => void
}

function Viewer({ publication: p, build, onError }: ViewerProps) {
  const navigate = useNavigate()
  const container = useRef<HTMLDivElement>(null)
  const [world, setWorld] = useState<World | null>(null)
  const [locked, setLocked] = useState(false)
  const whole = build.chunks.length <= MAX_WHOLE_SECTIONS
  const [settings, setSettings] = useViewerSettings(world, whole)
  const [pending, setPending] = useState<'copy' | 'download' | null>(null)
  const [message, setMessage] = useState<{ text: string; error: boolean } | null>(null)

  useEffect(() => {
    let world: World
    const settings = whole ? showWhole(loadSettings()) : loadSettings()
    try {
      world = new World({
        container: container.current!,
        map: build,
        source: build.chunks,
        settings,
        camera: overview(build.columns, settings.radius),
      })
    } catch (e) {
      console.error(e)
      onError('Cannot start the 3D view. Check that WebGL is enabled in the browser.')
      return
    }
    world.subscribe('pointer_lock', setLocked)
    setWorld(world)
    return () => {
      world.dispose()
      setWorld(null)
    }
  }, [build, whole, onError])

  const run = async (name: 'copy' | 'download', action: () => Promise<void>) => {
    setPending(name)
    setMessage(null)
    try {
      await action()
    } catch (e) {
      setMessage({ text: (e as Error).message, error: true })
    } finally {
      setPending(null)
    }
  }
  const copy = () => run('copy', async () => {
    const { id } = await copyPublication(p.id)
    await navigate(`/projects/${id}`)
  })
  const download = () => run('download', async () => {
    saveFile(await downloadPublication(p.id), `${p.title}.litematic`)
  })

  return (
    <main className="relative h-dvh overflow-hidden select-none">
      <div ref={container} className="absolute inset-0" />
      {locked && <Crosshair />}
      {world && (
        <div className="pointer-events-none absolute inset-0 flex flex-col justify-between gap-2 p-3">
          <div className={cn('flex min-h-0 items-start justify-between gap-2 *:pointer-events-auto', locked && 'invisible')}>
            <section className={cn(panel, 'flex max-h-full w-80 min-w-0 flex-col gap-3 p-3 text-sm')}>
              <div className="flex items-start gap-1">
                <Button asChild variant="ghost" size="icon" aria-label="Back to the community">
                  <Link to="/community"><ArrowLeftIcon /></Link>
                </Button>
                <div className="min-w-0 pt-1">
                  <h1 className="font-medium [overflow-wrap:anywhere]">{p.title}</h1>
                  <p className="text-muted-foreground [overflow-wrap:anywhere]">
                    by <AuthorLink name={p.author} /> · {date.format(new Date(p.createdAt))}
                  </p>
                </div>
              </div>
              {p.description && (
                <p className="max-h-32 overflow-y-auto whitespace-pre-line [overflow-wrap:anywhere] select-text sm:max-h-64">{p.description}</p>
              )}
              <p className="text-xs text-muted-foreground tabular-nums">{describeSize(p)}</p>
              <div className="flex flex-wrap gap-2">
                <Button size="sm" disabled={pending !== null} onClick={() => void copy()}>
                  <CopyIcon /> {pending === 'copy' ? 'Copying…' : 'Copy to my projects'}
                </Button>
                <Button size="sm" variant="outline" disabled={pending !== null} onClick={() => void download()}>
                  <DownloadIcon /> Download
                </Button>
                {p.mine && <UnpublishDialog publication={p} onDone={() => void navigate('/community')} />}
              </div>
            </section>
            <SettingsPopover settings={settings} whole={whole} onChange={setSettings} />
          </div>
          <div className="flex flex-wrap items-end gap-2">
            <div className="grid min-w-0 gap-2">
              {settings.debug && <div className="relative hidden sm:block"><DebugWindow world={world} /></div>}
              <Info world={world} message={message} />
            </div>
            <div className={cn('pointer-events-auto ml-auto', locked && 'invisible')}>
              <Hint text="WASD, Space and Shift to fly, Esc to exit">
                <Button onClick={() => world.lockPointer()}><MousePointer2Icon /> Fly</Button>
              </Hint>
            </div>
          </div>
        </div>
      )}
    </main>
  )
}
