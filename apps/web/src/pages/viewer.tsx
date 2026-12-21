import { useCallback, useEffect, useRef, useState } from 'react'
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
import { useEditor } from '@/features/editor/use-editor'
import { Avatars, usePeople } from '@/features/presence/avatars'
import { RenameProject } from '@/features/rename-project'
import { InvitesButton } from '@/features/sharing/invites-button'
import { ShareDialog } from '@/features/sharing/share-dialog'
import { useAccessChange } from '@/features/sharing/use-access'
import { Crosshair, Info, panel } from '@/features/viewer-overlay'
import { loadSettings, SettingsPopover, useViewerSettings } from '@/features/viewer-settings'
import { endSession, getMap, getToken, listMaps, type MapDetails } from '@/lib/api'
import { loadCamera, saveCamera } from '@/lib/saved-cameras'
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

function Viewer({ map: loaded, onError }: { map: MapDetails; onError: (message: string) => void }) {
  const container = useRef<HTMLDivElement>(null)
  const [world, setWorld] = useState<World | null>(null)
  const [name, refreshName] = useName(world, loaded)
  const map = { ...loaded, name }
  const [locked, setLocked] = useState(false)
  const [settings, setSettings] = useViewerSettings(world)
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
        map: loaded,
        source: { mapId: loaded.id, token: getToken() ?? '' },
        settings: loadSettings(),
        camera: loadCamera(loaded.id),
      })
    } catch (e) {
      console.error(e)
      onError('Cannot start the 3D view. Check that WebGL is enabled in the browser.')
      return
    }
    world.subscribe('pointer_lock', setLocked)
    world.subscribe('error', (code, message) => (code === 'unauthorized' ? endSession() : onError(message)))
    // After a logout the world still reports its last position, which must not be saved.
    world.subscribe('camera', (pose) => getToken() && saveCamera(loaded.id, pose))
    setWorld(world)
    return () => {
      world.dispose()
      setWorld(null)
    }
  }, [loaded, onError])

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
              <div className="min-w-0">
                <h1 className="truncate text-sm font-medium">{map.name}</h1>
                {map.origin && <Origin origin={map.origin} />}
              </div>
              {map.mine && <RenameProject map={map} onRenamed={refreshName} />}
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
              <Sidebar editor={editor} map={map} world={world} />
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

/** The owner may rename the project while it is open, in this tab or another one. */
function useName(world: World | null, { id, name }: MapDetails) {
  const [current, setCurrent] = useState(name)
  const refresh = useCallback(() => {
    listMaps().then((maps) => setCurrent((old) => maps.find((m) => m.id === id)?.name ?? old), () => {
      // The old name is fine until the next change.
    })
  }, [id])
  useAccessChange(world, refresh)
  return [current, refresh] as const
}

/** Whose build it was before it was copied. */
function Origin({ origin: { id, title, author, published } }: { origin: NonNullable<MapDetails['origin']> }) {
  return (
    <p className="truncate text-xs text-muted-foreground">
      Copied from {published
        ? <Link className="underline underline-offset-2 hover:text-foreground" to={`/community/${id}`}>{title}</Link>
        : title} by <Link className="underline underline-offset-2 hover:text-foreground" to={`/u/${encodeURIComponent(author)}`}>{author}</Link>
    </p>
  )
}
