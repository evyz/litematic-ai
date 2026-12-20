import { useEffect, useRef, useState } from 'react'
import { cn } from 'cn'
import { ArrowLeftIcon, MousePointer2Icon, PanelRightIcon, RotateCwIcon, SparklesIcon, Trash2Icon, UngroupIcon } from 'lucide-react'
import { Link, useParams } from 'react-router'
import { Alert, AlertDescription } from '@/components/ui/alert'
import { Button } from '@/components/ui/button'
import { ChatPanel } from '@/features/chat/chat-panel'
import { useChats } from '@/features/chat/use-chats'
import { DebugWindow } from '@/features/debug-window'
import { Sidebar } from '@/features/editor/sidebar'
import { Toolbar } from '@/features/editor/toolbar'
import { UndoDialog } from '@/features/editor/undo-dialog'
import { useEditor, type Editor } from '@/features/editor/use-editor'
import { Avatars, usePeople } from '@/features/presence/avatars'
import { InvitesButton } from '@/features/sharing/invites-button'
import { ShareDialog } from '@/features/sharing/share-dialog'
import { loadSettings, saveSettings, SettingsPopover } from '@/features/viewer-settings'
import { endSession, getMap, getToken, type MapDetails } from '@/lib/api'
import { loadCamera, saveCamera } from '@/lib/saved-cameras'
import type { ConnectionStatus } from '@/world/events'
import { World } from '@/world/world'
import { Hint } from '@/components/hint'

export default function ViewerPage() {
  const { id } = useParams()
  const [map, setMap] = useState<MapDetails | null>(null)
  const [error, setError] = useState<string | null>(null)

  useEffect(() => {
    const abort = new AbortController()
    getMap(id!, abort.signal).then(setMap, (e: Error) => {
      if (!abort.signal.aborted) setError(e.message)
    })
    return () => abort.abort()
  }, [id])

  if (map && !error) return <Viewer key={map.id} map={map} onError={setError} />
  return (
    <main className="mx-auto grid min-h-dvh max-w-sm content-center gap-4 p-4">
      {error ? (
        <>
          <Alert variant="destructive">
            <AlertDescription>{error}</AlertDescription>
          </Alert>
          <Button asChild variant="outline"><Link to="/">Back to projects</Link></Button>
        </>
      ) : (
        <p className="text-center text-muted-foreground">Opening the project…</p>
      )}
    </main>
  )
}

const panel = 'rounded-lg border bg-background/85 backdrop-blur-sm'

function Viewer({ map, onError }: { map: MapDetails; onError: (message: string) => void }) {
  const container = useRef<HTMLDivElement>(null)
  const [world, setWorld] = useState<World | null>(null)
  const [locked, setLocked] = useState(false)
  const [settings, setSettings] = useState(loadSettings)
  const [sidebar, setSidebar] = useState(() => innerWidth >= 768)
  const [chat, setChat] = useState(() => innerWidth >= 1024)
  const editor = useEditor(world, map.id)
  const chats = useChats(world, map.id)
  const { people, attention } = usePeople(world)
  const followed = attention?.following && people.find((p) => p.userId === attention.userId)

  /** There is no space for two panels on a phone. */
  const toggle = (panel: 'chat' | 'sidebar') => {
    const narrow = innerWidth < 768
    setChat(panel === 'chat' ? !chat : chat && !narrow)
    setSidebar(panel === 'sidebar' ? !sidebar : sidebar && !narrow)
  }

  useEffect(() => {
    let world: World
    try {
      world = new World({
        container: container.current!,
        map,
        token: getToken() ?? '',
        settings: loadSettings(),
        camera: loadCamera(map.id),
      })
    } catch (e) {
      console.error(e)
      onError('Cannot start the 3D view. Check that WebGL is enabled in the browser.')
      return
    }
    world.subscribe('pointer_lock', setLocked)
    world.subscribe('error', (code, message) => (code === 'unauthorized' ? endSession() : onError(message)))
    // After a logout the world still reports its last position, which must not be saved.
    world.subscribe('camera', (pose) => getToken() && saveCamera(map.id, pose))
    setWorld(world)
    return () => {
      world.dispose()
      setWorld(null)
    }
  }, [map, onError])

  useEffect(() => {
    saveSettings(settings)
    world?.configure(settings)
  }, [world, settings])

  useEffect(() => {
    const toggleDebug = (e: KeyboardEvent) => {
      if (e.code !== 'F3') return
      e.preventDefault() // the browser opens its search
      if (!e.repeat) setSettings((old) => ({ ...old, debug: !old.debug }))
    }
    window.addEventListener('keydown', toggleDebug)
    return () => window.removeEventListener('keydown', toggleDebug)
  }, [])

  return (
    <main className="relative h-dvh overflow-hidden select-none">
      <div ref={container} className="absolute inset-0" />
      {locked && <Crosshair />}
      <UndoDialog editor={editor} />
      {world && (
        <div className="pointer-events-none absolute inset-0 flex flex-col justify-between gap-2 p-3 *:pointer-events-none">
          <div className={cn('flex flex-wrap items-start justify-end gap-2 *:pointer-events-auto', locked && 'invisible')}>
            <div className={cn(panel, 'mr-auto flex max-w-full min-w-0 items-center gap-1 p-1 pr-3')}>
              <Button asChild variant="ghost" size="icon" aria-label="Back to projects">
                <Link to="/"><ArrowLeftIcon /></Link>
              </Button>
              <h1 className="truncate text-sm font-medium">{map.name}</h1>
            </div>
            <Avatars world={world} people={people} attention={attention} />
            <Button
              variant="outline" aria-pressed={chat}
              className="bg-background/85 dark:bg-background/85" onClick={() => toggle('chat')}
            >
              <SparklesIcon /> AI
            </Button>
            <Button
              variant="outline" size="icon" aria-label="Editor panel" aria-pressed={sidebar}
              className="bg-background/85 dark:bg-background/85" onClick={() => toggle('sidebar')}
            >
              <PanelRightIcon />
            </Button>
            <ShareDialog map={map} world={world} className="bg-background/85 dark:bg-background/85" />
            <InvitesButton world={world} className="bg-background/85 dark:bg-background/85" />
            <SettingsPopover settings={settings} onChange={setSettings} />
          </div>
          <div className="relative flex min-h-0 flex-1 items-start gap-2">
            <div className={cn('pointer-events-auto flex h-full max-w-full shrink-0', (locked || !chat) && 'hidden')}>
              <ChatPanel
                chats={chats} mapId={map.id}
                onPlace={(id) => {
                  void editor.startPlacing(id)
                  if (innerWidth < 768) setChat(false)
                }}
              />
            </div>
            {settings.debug && <DebugWindow world={world} />}
            {/* Only hidden, so that the rules stay after flying around. */}
            <div className={cn('pointer-events-auto absolute top-0 right-0 flex max-h-full max-w-full', (locked || !sidebar) && 'hidden')}>
              <Sidebar editor={editor} mapName={map.name} />
            </div>
          </div>
          {followed && (
            <p role="status" className={cn(panel, 'mx-auto px-3 py-1.5 text-sm')}>
              Following <strong className="font-medium">{followed.name}</strong>, move to stop
            </p>
          )}
          {editor.placing && (
            <div className={cn(panel, 'mx-auto flex max-w-full flex-wrap items-center gap-2 p-1 pl-3 text-sm *:pointer-events-auto')}>
              {editor.placing.kind === 'group'
                ? <span className="min-w-0 truncate">Click a block to move <strong className="font-medium">{editor.placing.group.name}</strong> there</span>
                : 'Click a block to place the build on it'}
              <Button size="sm" variant="outline" disabled={editor.pending} onClick={editor.rotate}><RotateCwIcon /> Rotate (R)</Button>
              {editor.placing.kind === 'group' && (
                <>
                  <Hint text="Make its blocks ordinary ones">
                    <Button size="sm" variant="outline" disabled={editor.pending} onClick={() => editor.changeHeld('ungroup')}>
                      <UngroupIcon /> Ungroup
                    </Button>
                  </Hint>
                  <Hint text="What was under it comes back">
                    <Button size="sm" variant="outline" disabled={editor.pending} onClick={() => editor.changeHeld('remove')}>
                      <Trash2Icon /> Delete
                    </Button>
                  </Hint>
                </>
              )}
              <Button size="sm" variant="ghost" onClick={editor.stopPlacing}>Cancel (Esc)</Button>
            </div>
          )}
          <div className="flex flex-wrap items-end gap-2">
            <Info world={world} message={editor.message} />
            <div className="pointer-events-auto ml-auto"><Toolbar editor={editor} /></div>
            <div className={cn('pointer-events-auto', locked && 'invisible')}>
              <Hint text="WASD, Space and Shift to fly, Esc to exit">
                <Button onClick={() => world.lockPointer()}>
                  <MousePointer2Icon /> Fly
                </Button>
              </Hint>
            </div>
          </div>
        </div>
      )}
    </main>
  )
}

/** Separate from the viewer, so that looking around redraws only this panel. */
function Info({ world, message }: { world: World; message: Editor['message'] }) {
  const [target, setTarget] = useState<string | null>(null)
  const [status, setStatus] = useState<ConnectionStatus>('connecting')

  useEffect(() => {
    const unsubscribe = [
      world.subscribe('target', setTarget),
      world.subscribe('connection', setStatus),
    ]
    return () => unsubscribe.forEach((stop) => stop())
  }, [world])

  return (
    <div className={cn(panel, 'grid max-w-full gap-0.5 px-3 py-2 text-xs tabular-nums')}>
      {status === 'offline' && <p className="text-destructive">Connection lost, reconnecting…</p>}
      {message && <p role="status" className={cn(message.error && 'text-destructive')}>{message.text}</p>}
      {target && <p className="font-medium break-all">{target}</p>}
      <p className="text-muted-foreground">Drag to look, WASD to move, Space and Shift for height</p>
    </div>
  )
}

function Crosshair() {
  return (
    <div className="pointer-events-none absolute top-1/2 left-1/2 size-5 -translate-1/2 mix-blend-difference">
      <div className="absolute top-0 left-1/2 h-full w-0.5 -translate-x-1/2 bg-white" />
      <div className="absolute top-1/2 left-0 h-0.5 w-full -translate-y-1/2 bg-white" />
    </div>
  )
}
