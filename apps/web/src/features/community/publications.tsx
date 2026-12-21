import { useEffect, useState } from 'react'
import { BoxIcon } from 'lucide-react'
import { Link } from 'react-router'
import { Hint } from '@/components/hint'
import { Button } from '@/components/ui/button'
import { Skeleton } from '@/components/ui/skeleton'
import { getPicture, listPublications, type Publication } from '@/lib/api'

const date = new Intl.DateTimeFormat('en', { dateStyle: 'medium' })

/** Published builds of everyone or of one author, the newest first. */
export function Publications({ author, empty }: { author?: string; empty: string }) {
  const [list, setList] = useState<Publication[] | null>(null)
  const [hasMore, setHasMore] = useState(false)
  const [pending, setPending] = useState(false)
  const [error, setError] = useState<string | null>(null)
  const [attempt, setAttempt] = useState(0)

  useEffect(() => {
    const abort = new AbortController()
    setList(null)
    setError(null)
    listPublications(author, undefined, abort.signal).then((page) => {
      setList(page.publications)
      setHasMore(page.hasMore)
    }, (e: Error) => !abort.signal.aborted && setError(e.message))
    return () => abort.abort()
  }, [author, attempt])

  const more = async () => {
    setPending(true)
    setError(null)
    try {
      const page = await listPublications(author, list!.at(-1)!.id)
      setList([...list!, ...page.publications])
      setHasMore(page.hasMore)
    } catch (e) {
      setError((e as Error).message)
    } finally {
      setPending(false)
    }
  }

  return (
    <div className="grid gap-4">
      {list?.length === 0 && (
        <div className="grid justify-items-center gap-2 rounded-xl border border-dashed px-4 py-16 text-center">
          <BoxIcon className="size-8 text-muted-foreground" />
          <p className="text-sm text-muted-foreground">{empty}</p>
        </div>
      )}
      <ul className="grid gap-4 sm:grid-cols-2 lg:grid-cols-3">
        {!list && !error && [1, 2, 3].map((i) => <Skeleton key={i} className="h-60 rounded-xl" />)}
        {list?.map((p) => <li key={p.id} className="min-w-0"><Item publication={p} withAuthor={author === undefined} /></li>)}
      </ul>
      {error && (
        <p role="alert" className="flex items-center gap-3 text-sm text-destructive">
          {error}
          <Button size="sm" variant="outline" onClick={() => (list ? void more() : setAttempt((n) => n + 1))}>Retry</Button>
        </p>
      )}
      {hasMore && !error && (
        <Button className="mx-auto" variant="outline" disabled={pending} onClick={() => void more()}>
          {pending ? 'Loading…' : 'Show more'}
        </Button>
      )}
    </div>
  )
}

function Item({ publication: p, withAuthor }: { publication: Publication; withAuthor: boolean }) {
  return (
    <article className="overflow-hidden rounded-xl border bg-card transition-colors hover:bg-accent">
      <Link to={`/community/${p.id}`} className="block outline-none focus-visible:ring-3 focus-visible:ring-ring/50" aria-label={p.title}>
        <Picture publication={p} />
      </Link>
      <div className="grid gap-1 p-4 text-sm">
        <Hint text={p.title} side="bottom">
          <Link to={`/community/${p.id}`} className="truncate font-medium">{p.title}</Link>
        </Hint>
        <p className="truncate text-muted-foreground">
          {withAuthor && <>by <AuthorLink name={p.author} /> · </>}{date.format(new Date(p.createdAt))}
        </p>
        <p className="truncate text-xs text-muted-foreground tabular-nums">{describeSize(p)}</p>
      </div>
    </article>
  )
}

export const describeSize = ({ width, height, length, blocks }: Publication) =>
  `${width} × ${height} × ${length} · ${blocks.toLocaleString('en')} ${blocks === 1 ? 'block' : 'blocks'}`

export function AuthorLink({ name }: { name: string }) {
  return <Link to={`/u/${encodeURIComponent(name)}`} className="underline underline-offset-2 hover:text-foreground">{name}</Link>
}

/** An image tag cannot send the token, so the picture is loaded by a request. */
function Picture({ publication: { id, hasPreview } }: { publication: Publication }) {
  const [url, setUrl] = useState<string | null>(null)

  useEffect(() => {
    if (!hasPreview) return
    const abort = new AbortController()
    let url: string | undefined
    getPicture(id, abort.signal).then((blob) => {
      if (abort.signal.aborted) return
      url = URL.createObjectURL(blob)
      setUrl(url)
    }, () => {
      // The card is useful without it too.
    })
    return () => {
      abort.abort()
      if (url) URL.revokeObjectURL(url)
    }
  }, [id, hasPreview])

  return (
    <div className="grid aspect-video place-items-center bg-muted">
      {url ? <img src={url} alt="" className="size-full object-cover" /> : <BoxIcon className="size-8 text-muted-foreground" />}
    </div>
  )
}
