import { useCallback, useState } from 'react'
import { cn } from 'cn'
import { BoxIcon, EarthIcon, LogOutIcon } from 'lucide-react'
import { Link } from 'react-router'
import { Alert, AlertDescription } from '@/components/ui/alert'
import { Button } from '@/components/ui/button'
import { Card, CardDescription, CardHeader, CardTitle } from '@/components/ui/card'
import { Skeleton } from '@/components/ui/skeleton'
import { AccountBar } from '@/features/wallet/profile'
import { DeleteProject } from '@/features/delete-project'
import { RenameProject } from '@/features/rename-project'
import { NewProjectDialog } from '@/features/new-project-dialog'
import { InvitesButton } from '@/features/sharing/invites-button'
import { useAccessChange } from '@/features/sharing/use-access'
import { listMaps, logout, type MapSummary } from '@/lib/api'
import { Hint } from '@/components/hint'

const dateFormat = new Intl.DateTimeFormat('en', { dateStyle: 'medium', timeStyle: 'short' })

export function ProjectsPage() {
  const [maps, setMaps] = useState<MapSummary[] | null>(null)
  const [error, setError] = useState<string | null>(null)

  const refresh = useCallback(() => {
    listMaps().then((next) => {
      setMaps(next)
      setError(null)
    }, (e: Error) => setError(e.message))
  }, [])
  useAccessChange(null, refresh)

  return (
    <main className="mx-auto w-full max-w-5xl p-4 sm:p-8">
      <header className="mb-8 flex flex-wrap items-center gap-2">
        <h1 className="mr-auto text-2xl font-semibold">Projects</h1>
        <Button variant="outline" asChild><Link to="/community"><EarthIcon /> Community</Link></Button>
        <AccountBar />
        <InvitesButton />
        <NewProjectDialog />
        <Hint text="Log out">
          <Button variant="ghost" size="icon" aria-label="Log out" onClick={logout}>
            <LogOutIcon />
          </Button>
        </Hint>
      </header>

      {error && (
        <Alert variant="destructive">
          <AlertDescription>{error}</AlertDescription>
        </Alert>
      )}
      {maps?.length === 0 && (
        <div className="grid justify-items-center gap-2 rounded-xl border border-dashed py-20 text-center">
          <BoxIcon className="size-8 text-muted-foreground" />
          <p className="font-medium">No projects yet</p>
          <p className="text-sm text-muted-foreground">Create one from a .litematic file.</p>
        </div>
      )}
      <ul className="grid gap-4 sm:grid-cols-2 lg:grid-cols-3">
        {!maps && !error && [1, 2, 3].map((i) => <Skeleton key={i} className="h-24 rounded-xl" />)}
        {maps?.map((map) => (
          <li key={map.id} className="relative">
            <Link to={`/projects/${map.id}`} className="block rounded-xl outline-none focus-visible:ring-3 focus-visible:ring-ring/50">
              <Card className="transition-colors hover:bg-accent">
                <CardHeader>
                  <Hint text={map.name} side="bottom">
                    <CardTitle className={cn('truncate', map.mine && 'pr-16')}>{map.name}</CardTitle>
                  </Hint>
                  <CardDescription className="truncate">
                    {!map.mine && `by ${map.owner} · `}{dateFormat.format(new Date(map.createdAt))}
                  </CardDescription>
                </CardHeader>
              </Card>
            </Link>
            {map.mine && (
              <div className="absolute top-2 right-2 flex text-muted-foreground">
                <RenameProject map={map} onRenamed={refresh} />
                <DeleteProject map={map} onDeleted={refresh} />
              </div>
            )}
          </li>
        ))}
      </ul>
    </main>
  )
}
