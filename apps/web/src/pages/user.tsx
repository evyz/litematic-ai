import { useEffect, useState } from 'react'
import { ArrowLeftIcon, LockIcon } from 'lucide-react'
import { Link, useParams } from 'react-router'
import { ApiError, getProfile, timeZone, type DaySpending, type PublicProfile } from '@/lib/api'
import { Publications } from '@/features/community/publications'
import { PublishedPacks } from '@/features/packs/published-packs'
import { SpendingCalendar } from '@/features/wallet/spending-calendar'

// The same array every time, the calendar reloads when it changes.
const NO_DAYS: DaySpending[] = []

/** The profile of any user by name: only what its owner has chosen to show. */
export function UserPage() {
  const { name = '' } = useParams()
  const [profile, setProfile] = useState<PublicProfile | null>(null)
  const [error, setError] = useState<string | null>(null)

  useEffect(() => {
    const abort = new AbortController()
    setProfile(null)
    setError(null)
    getProfile(name, timeZone(), abort.signal).then(setProfile, (e: Error) => {
      if (abort.signal.aborted) return
      setError(e instanceof ApiError && e.status === 404 ? `There is no user ${name}` : e.message)
    })
    return () => abort.abort()
  }, [name])

  return (
    <main className="mx-auto w-full max-w-5xl space-y-6 p-4 sm:p-8">
      <Link className="inline-flex items-center gap-2 text-sm text-muted-foreground hover:text-foreground" to="/">
        <ArrowLeftIcon size={16} /> Projects
      </Link>
      <header>
        <h1 className="truncate text-2xl font-semibold">{profile?.name ?? name}</h1>
        <p className="text-muted-foreground">Public profile</p>
      </header>
      {error && <p role="alert" className="text-destructive">{error}</p>}
      {!profile && !error && <p className="text-muted-foreground">Loading…</p>}
      {profile && (profile.showSpending ? (
        <>
          <dl className="grid grid-cols-2 gap-3 tabular-nums sm:grid-cols-4">
            <div className="rounded-xl border bg-card p-5">
              <dt className="text-sm text-muted-foreground">Total spent</dt>
              <dd className="my-2 text-2xl font-semibold">{(profile.spent ?? 0).toLocaleString('en')}</dd>
              <dd className="text-sm text-muted-foreground">All time</dd>
            </div>
          </dl>
          <SpendingCalendar spent={profile.spent ?? 0} rows={profile.days ?? NO_DAYS} />
        </>
      ) : (
        <p className="flex items-center gap-2 rounded-xl border bg-card p-5 text-sm text-muted-foreground">
          <LockIcon size={16} /> {profile.name} keeps their token activity private.
        </p>
      ))}
      {profile && (
        <section className="space-y-4">
          <h2 className="text-lg font-semibold">Published builds</h2>
          <Publications author={profile.name} empty={`${profile.name} has not published anything yet.`} />
        </section>
      )}
      {profile && (
        <section className="space-y-4">
          <h2 className="text-lg font-semibold">Texture packs</h2>
          <PublishedPacks author={profile.name} empty={`${profile.name} has not published texture packs yet.`} />
        </section>
      )}
    </main>
  )
}
