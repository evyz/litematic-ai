import { useCallback, useState } from 'react'
import { BellIcon } from 'lucide-react'
import { useNavigate } from 'react-router'
import { Button } from '@/components/ui/button'
import { Popover, PopoverContent, PopoverTitle, PopoverTrigger } from '@/components/ui/popover'
import { acceptInvite, declineInvite, listInvites, type Invite } from '@/lib/api'
import type { World } from '@/world/world'
import { useAccessChange } from './use-access'
import { Hint } from '@/components/hint'

/** Notifications. So far there are only invites to projects. */
export function InvitesButton({ world = null, className }: { world?: World | null; className?: string }) {
  const navigate = useNavigate()
  const [open, setOpen] = useState(false)
  const [invites, setInvites] = useState<Invite[]>([])
  const [error, setError] = useState<string | null>(null)
  const [pending, setPending] = useState(false)

  const refresh = useCallback(() => {
    listInvites().then(setInvites, (e: Error) => setError(e.message))
  }, [])
  useAccessChange(world, refresh)

  const answer = async (invite: Invite, accept: boolean) => {
    setPending(true)
    setError(null)
    try {
      await (accept ? acceptInvite : declineInvite)(invite.id)
      setInvites((old) => old.filter((i) => i.id !== invite.id))
      if (accept) {
        setOpen(false)
        await navigate(`/projects/${invite.mapId}`)
      }
    } catch (e) {
      setError((e as Error).message)
      refresh()
    } finally {
      setPending(false)
    }
  }

  return (
    <Popover
      open={open}
      onOpenChange={(next) => {
        setOpen(next)
        setError(null)
        if (next) refresh() // some may have expired
      }}
    >
      <Hint text="Notifications">
        <PopoverTrigger asChild>
          <Button
            variant="outline" size="icon" className={`relative ${className ?? ''}`}
            aria-label={invites.length ? `Notifications: ${invites.length} new` : 'Notifications'}
          >
            <BellIcon />
            {invites.length > 0 && (
              <span className="absolute -top-1 -right-1 grid h-4 min-w-4 place-items-center rounded-full bg-destructive px-1 text-[10px] font-medium text-white tabular-nums">
                {invites.length}
              </span>
            )}
          </Button>
        </PopoverTrigger>
      </Hint>
      <PopoverContent align="end">
        <PopoverTitle>Notifications</PopoverTitle>
        {!invites.length && !error && <p className="text-xs text-muted-foreground">Nothing new.</p>}
        {invites.map((invite) => (
          <div key={invite.id} className="grid gap-2 border-t pt-2.5">
            <p className="break-words">
              <strong className="font-medium">{invite.owner}</strong> invites you to build in{' '}
              <strong className="font-medium">{invite.mapName}</strong>
            </p>
            <p className="text-xs text-muted-foreground">Expires {timeLeft(invite.expiresAt)}</p>
            <div className="flex gap-2">
              <Button size="sm" disabled={pending} onClick={() => void answer(invite, true)}>Accept</Button>
              <Button size="sm" variant="outline" disabled={pending} onClick={() => void answer(invite, false)}>Decline</Button>
            </div>
          </div>
        ))}
        {error && <p role="alert" className="text-xs text-destructive">{error}</p>}
      </PopoverContent>
    </Popover>
  )
}

const relative = new Intl.RelativeTimeFormat('en')

export function timeLeft(expiresAt: string, now = Date.now()) {
  const minutes = Math.max(1, Math.round((Date.parse(expiresAt) - now) / 60_000))
  return minutes < 60 ? relative.format(minutes, 'minute') : relative.format(Math.round(minutes / 60), 'hour')
}
