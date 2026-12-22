import { useEffect, useState } from 'react'
import { CheckIcon, ImageIcon, LoaderCircleIcon } from 'lucide-react'
import { Hint } from '@/components/hint'
import { Button } from '@/components/ui/button'
import { Skeleton } from '@/components/ui/skeleton'
import { listPublishedPacks, texturePackIcon, type TexturePackSummary } from '@/lib/api'
import { AuthorLink } from '@/features/community/publications'
import { choosePack, describePack, useCurrentTexturePack } from './texture-pack'
import { PackIcon } from './texture-packs-dialog'

const date = new Intl.DateTimeFormat('en', { dateStyle: 'medium' })

/** Published texture packs of everyone or of one author, the newest first. */
export function PublishedPacks({ author, empty }: { author?: string; empty: string }) {
  const [list, setList] = useState<TexturePackSummary[] | null>(null)
  const [next, setNext] = useState(0)
  const [pending, setPending] = useState(false)
  const [busy, setBusy] = useState<string | null>(null)
  const [error, setError] = useState<string | null>(null)
  const [attempt, setAttempt] = useState(0)
  const current = useCurrentTexturePack()?.id ?? null

  useEffect(() => {
    const abort = new AbortController()
    setList(null)
    setError(null)
    listPublishedPacks(author, undefined, abort.signal).then((page) => {
      setList(page.packs)
      setNext(page.next)
    }, (e: Error) => !abort.signal.aborted && setError(e.message))
    return () => abort.abort()
  }, [author, attempt])

  const more = async () => {
    setPending(true)
    setError(null)
    try {
      const page = await listPublishedPacks(author, next)
      setList([...list!, ...page.packs])
      setNext(page.next)
    } catch (e) {
      setError((e as Error).message)
    } finally {
      setPending(false)
    }
  }

  const use = async (id: string | null) => {
    setBusy(id ?? 'built-in')
    setError(null)
    try {
      await choosePack(id)
    } catch (e) {
      setError((e as Error).message)
    } finally {
      setBusy(null)
    }
  }

  return (
    <div className="grid gap-4">
      {list?.length === 0 && (
        <div className="grid justify-items-center gap-2 rounded-xl border border-dashed px-4 py-16 text-center">
          <ImageIcon className="size-8 text-muted-foreground" />
          <p className="text-sm text-muted-foreground">{empty}</p>
        </div>
      )}
      <ul className="grid gap-4 sm:grid-cols-2 lg:grid-cols-3">
        {!list && !error && [1, 2, 3].map((i) => <Skeleton key={i} className="h-36 rounded-xl" />)}
        {list?.map((p) => (
          <li key={p.id} className="min-w-0">
            <Card
              pack={p} withAuthor={author === undefined} used={current === p.id} busy={busy === p.id}
              disabled={busy !== null} onUse={() => void use(current === p.id ? null : p.id)}
            />
          </li>
        ))}
      </ul>
      {error && (
        <p role="alert" className="flex items-center gap-3 text-sm text-destructive">
          {error}
          {!list && <Button size="sm" variant="outline" onClick={() => setAttempt((n) => n + 1)}>Retry</Button>}
        </p>
      )}
      {next > 0 && (
        <Button className="mx-auto" variant="outline" disabled={pending} onClick={() => void more()}>
          {pending ? 'Loading…' : 'Show more'}
        </Button>
      )}
    </div>
  )
}

interface CardProps {
  pack: TexturePackSummary
  withAuthor: boolean
  used: boolean
  busy: boolean
  disabled: boolean
  onUse: () => void
}

function Card({ pack: p, withAuthor, used, busy, disabled, onUse }: CardProps) {
  return (
    <article className="grid h-full gap-3 rounded-xl border bg-card p-4 text-sm">
      <div className="flex min-w-0 items-start gap-3">
        <PackIcon url={p.hasIcon ? texturePackIcon(p.id) : undefined} className="size-14" />
        <div className="grid min-w-0 flex-1 gap-0.5">
          <Hint text={p.name} side="bottom">
            <h3 className="truncate font-medium">{p.name}</h3>
          </Hint>
          <p className="truncate text-muted-foreground">
            {withAuthor && <>by <AuthorLink name={p.author} /> · </>}{date.format(new Date(p.publishedAt!))}
          </p>
          <p className="truncate text-xs text-muted-foreground tabular-nums">{describePack(p)}</p>
        </div>
      </div>
      {p.description && <p className="line-clamp-2 text-muted-foreground">{p.description}</p>}
      <Button
        size="sm" variant={used ? 'secondary' : 'outline'} className="mt-auto justify-self-start" disabled={disabled}
        onClick={onUse} aria-label={used ? `Stop using ${p.name}` : `Use ${p.name}`}
      >
        {busy ? <LoaderCircleIcon className="animate-spin" /> : used && <CheckIcon />}
        {used ? 'In use' : 'Use'}
      </Button>
    </article>
  )
}
