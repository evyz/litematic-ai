import { useEffect, useId, useRef, useState, type ReactNode } from 'react'
import { CheckIcon, GlobeIcon, ImageIcon, LoaderCircleIcon, Trash2Icon, UploadIcon } from 'lucide-react'
import { Link } from 'react-router'
import { cn } from 'cn'
import { Button } from '@/components/ui/button'
import {
  Dialog, DialogContent, DialogDescription, DialogHeader, DialogTitle, DialogTrigger,
} from '@/components/ui/dialog'
import { Hint } from '@/components/hint'
import {
  deleteTexturePack, listTexturePacks, publishTexturePack, texturePackIcon, unpublishTexturePack, uploadTexturePack,
  type TexturePackSummary,
} from '@/lib/api'
import { applyTexturePack, choosePack, describePack, useCurrentTexturePack } from './texture-pack'

type Panel = { id: string; kind: 'publish' | 'unpublish' | 'delete' } | null

/** Upload, choose, publish and delete texture packs. The choice is kept on the server, for every device. */
export function TexturePacksDialog({ children }: { children: ReactNode }) {
  const [open, setOpen] = useState(false)
  const [packs, setPacks] = useState<TexturePackSummary[] | null>(null)
  const [busy, setBusy] = useState<string | null>(null)
  const [error, setError] = useState<string | null>(null)
  const [panel, setPanel] = useState<Panel>(null)
  const current = useCurrentTexturePack()
  const input = useRef<HTMLInputElement>(null)

  useEffect(() => {
    if (!open) return
    setError(null)
    setPanel(null)
    listTexturePacks().then(setPacks, (e: Error) => setError(e.message))
  }, [open])

  const act = async (what: string, action: () => Promise<void>) => {
    setBusy(what)
    setError(null)
    try {
      await action()
      setPanel(null)
    } catch (e) {
      setError((e as Error).message)
    } finally {
      setBusy(null)
    }
  }

  const choose = (id: string | null) => act(id ?? 'built-in', () => choosePack(id))

  const upload = (file: File) => act('upload', async () => {
    const pack = await uploadTexturePack(file)
    setPacks((old) => [pack, ...(old ?? [])])
    await choosePack(pack.id)
  })

  const replace = (pack: TexturePackSummary) => setPacks((old) => old?.map((p) => (p.id === pack.id ? pack : p)) ?? null)

  const remove = (id: string) => act(id, async () => {
    await deleteTexturePack(id)
    setPacks((old) => old?.filter((p) => p.id !== id) ?? null)
    // The server has chosen the built-in textures already.
    if (id === current?.id) await applyTexturePack(null)
  })

  const publish = (id: string) => act(id, async () => replace(await publishTexturePack(id, true)))

  const unpublish = (pack: TexturePackSummary) => act(pack.id, async () => {
    await unpublishTexturePack(pack.id)
    replace({ ...pack, publishedAt: null })
  })

  // A community pack is chosen: it is not in the own list, but stays visible here.
  const foreign = current && packs && !packs.some((p) => p.id === current.id) ? current : null

  return (
    <Dialog open={open} onOpenChange={setOpen}>
      <DialogTrigger asChild>{children}</DialogTrigger>
      <DialogContent className="max-h-[85dvh] grid-rows-[auto_minmax(0,1fr)_auto]">
        <DialogHeader>
          <DialogTitle>Texture packs</DialogTitle>
          <DialogDescription>
            Upload a Minecraft resource pack (.zip) or the game itself (.jar from the versions folder of the game).
            Only block textures are kept. Missing textures come from the built-in ones. More packs are
            in the <Link to="/community?tab=textures" className="underline underline-offset-2 hover:text-foreground">community</Link>.
          </DialogDescription>
        </DialogHeader>
        <div className="-mx-2 grid content-start gap-1 overflow-y-auto px-2">
          <Row
            name="Built-in" details="Pixel Perfection CE, 16x" chosen={!current}
            busy={busy === 'built-in'} disabled={busy !== null} onChoose={() => void choose(null)}
          />
          {foreign && (
            <Row
              name={foreign.name} details="From the community" chosen busy={false} disabled={busy !== null}
              icon={texturePackIcon(foreign.id)} onChoose={() => {}}
            />
          )}
          {packs?.map((p) => {
            const open = panel?.id === p.id ? panel.kind : null
            const toggle = (kind: NonNullable<Panel>['kind']) => setPanel(open === kind ? null : { id: p.id, kind })
            return (
              <div key={p.id} className="grid gap-1">
                <Row
                  name={p.name} chosen={current?.id === p.id} busy={busy === p.id} disabled={busy !== null}
                  icon={p.hasIcon ? texturePackIcon(p.id) : undefined}
                  details={p.publishedAt ? `${describePack(p)} · Public` : describePack(p)}
                  description={p.description} onChoose={() => void choose(p.id)}
                >
                  <Hint text={p.publishedAt ? 'In the community' : 'Publish'}>
                    <Button
                      size="icon-sm" variant={open === 'publish' || open === 'unpublish' ? 'secondary' : 'ghost'}
                      aria-label={p.publishedAt ? `Unpublish ${p.name}` : `Publish ${p.name}`} disabled={busy !== null}
                      onClick={() => toggle(p.publishedAt ? 'unpublish' : 'publish')}
                    >
                      <GlobeIcon />
                    </Button>
                  </Hint>
                  <Hint text="Delete">
                    <Button
                      size="icon-sm" variant={open === 'delete' ? 'secondary' : 'ghost'} aria-label={`Delete ${p.name}`}
                      disabled={busy !== null} onClick={() => toggle('delete')}
                    >
                      <Trash2Icon />
                    </Button>
                  </Hint>
                </Row>
                {open === 'publish' && <PublishPanel disabled={busy !== null} onPublish={() => void publish(p.id)} />}
                {open === 'unpublish' && (
                  <Confirm
                    text="The pack is in the community. Unpublish it? Those who use it will get the built-in textures."
                    action="Unpublish" disabled={busy !== null} onConfirm={() => void unpublish(p)}
                  />
                )}
                {open === 'delete' && (
                  <Confirm
                    text={p.publishedAt
                      ? 'Delete the pack? It leaves the community too, and those who use it will get the built-in textures.'
                      : 'Delete the pack? This cannot be undone.'}
                    action="Delete" destructive disabled={busy !== null} onConfirm={() => void remove(p.id)}
                  />
                )}
              </div>
            )
          })}
          {!packs && !error && <p className="px-2 text-sm text-muted-foreground">Loading…</p>}
        </div>
        <div className="grid gap-2">
          <p className="text-xs text-muted-foreground">
            Built-in textures:{' '}
            <a href="https://github.com/Athemis/PixelPerfectionCE" target="_blank" rel="noreferrer" className="underline underline-offset-2 hover:text-foreground">
              Pixel Perfection CE
            </a>{' '}
            by XSSheep and the community,{' '}
            <a href="https://creativecommons.org/licenses/by-sa/4.0/" target="_blank" rel="noreferrer" className="underline underline-offset-2 hover:text-foreground">
              CC BY-SA 4.0
            </a>. Newer blocks get generated textures.
          </p>
          {error && <p role="alert" className="text-sm text-destructive">{error}</p>}
          <input
            ref={input} type="file" accept=".zip,.jar" hidden
            onChange={(e) => {
              const file = e.target.files?.[0]
              e.target.value = ''
              if (file) void upload(file)
            }}
          />
          <Button disabled={busy !== null} onClick={() => input.current?.click()}>
            {busy === 'upload' ? <LoaderCircleIcon className="animate-spin" /> : <UploadIcon />}
            {busy === 'upload' ? 'Uploading…' : 'Upload .zip or .jar'}
          </Button>
        </div>
      </DialogContent>
    </Dialog>
  )
}

function PublishPanel({ disabled, onPublish }: { disabled: boolean; onPublish: () => void }) {
  const [rights, setRights] = useState(false)
  const id = useId()
  return (
    <div className="grid gap-3 rounded-lg bg-muted/60 p-3 text-sm">
      <p className="text-muted-foreground">Everyone will see the pack in the community and may use it.</p>
      <label htmlFor={id} className="flex items-start gap-2">
        <input
          id={id} type="checkbox" checked={rights} onChange={(e) => setRights(e.target.checked)}
          className="mt-0.5 size-4 shrink-0 accent-primary"
        />
        I made these textures or have the rights to share them.
      </label>
      <Button size="sm" className="justify-self-end" disabled={disabled || !rights} onClick={onPublish}>Publish</Button>
    </div>
  )
}

interface ConfirmProps {
  text: string
  action: string
  destructive?: boolean
  disabled: boolean
  onConfirm: () => void
}

function Confirm({ text, action, destructive = false, disabled, onConfirm }: ConfirmProps) {
  return (
    <div className="flex items-center gap-3 rounded-lg bg-muted/60 p-3 text-sm">
      <p className="flex-1 text-muted-foreground">{text}</p>
      <Button size="sm" variant={destructive ? 'destructive' : 'outline'} disabled={disabled} onClick={onConfirm}>{action}</Button>
    </div>
  )
}

interface RowProps {
  name: string
  details: string
  description?: string
  icon?: string
  chosen: boolean
  busy: boolean
  disabled: boolean
  onChoose: () => void
  /** Buttons on the right. */
  children?: ReactNode
}

function Row({ name, details, description, icon, chosen, busy, disabled, onChoose, children }: RowProps) {
  return (
    <div className={cn('flex items-center gap-1 rounded-lg border', chosen ? 'border-primary bg-muted' : 'border-transparent')}>
      <button
        type="button" aria-pressed={chosen} disabled={disabled} onClick={onChoose}
        className="flex min-w-0 flex-1 items-center gap-3 rounded-lg p-2 text-left hover:bg-muted disabled:opacity-60"
      >
        <PackIcon url={icon} />
        <span className="grid min-w-0 flex-1">
          <span className="truncate text-sm font-medium">{name}</span>
          <span className="truncate text-xs text-muted-foreground tabular-nums">{details}</span>
          {description && <span className="truncate text-xs text-muted-foreground">{description}</span>}
        </span>
        {busy ? <LoaderCircleIcon className="size-4 shrink-0 animate-spin" /> : chosen && <CheckIcon className="size-4 shrink-0" />}
      </button>
      {children && <div className="mr-1 flex">{children}</div>}
    </div>
  )
}

export function PackIcon({ url, className }: { url?: string; className?: string }) {
  const [broken, setBroken] = useState(false)
  return (
    <span className={cn('grid size-10 shrink-0 place-items-center overflow-hidden rounded-md bg-muted text-muted-foreground', className)}>
      {url && !broken
        ? <img src={url} alt="" className="size-full [image-rendering:pixelated]" onError={() => setBroken(true)} />
        : <ImageIcon className="size-5" />}
    </span>
  )
}
