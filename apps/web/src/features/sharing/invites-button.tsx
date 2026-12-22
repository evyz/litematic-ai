import { useCallback, useEffect, useState } from 'react'
import { BellIcon, CoinsIcon } from 'lucide-react'
import { useNavigate } from 'react-router'
import { Button } from '@/components/ui/button'
import { Popover, PopoverContent, PopoverTitle, PopoverTrigger } from '@/components/ui/popover'
import { onAccountEvent } from '@/lib/account-events'
import { acceptInvite, declineInvite, entryTitle, listCredits, listInvites, seeCredits, type Invite, type WalletEntry } from '@/lib/api'
import type { World } from '@/world/world'
import { useAccessChange } from './use-access'
import { Hint } from '@/components/hint'

/** Notifications: invites to projects and tokens added to the wallet. */
export function InvitesButton({ world = null, className }: { world?: World | null; className?: string }) {
  const navigate = useNavigate()
  const [open, setOpen] = useState(false)
  const [invites, setInvites] = useState<Invite[]>([])
  const [credits, setCredits] = useState<WalletEntry[]>([])
  const [error, setError] = useState<string | null>(null)
  const [pending, setPending] = useState(false)

  const refresh = useCallback(() => {
    listInvites().then(setInvites, (e: Error) => setError(e.message))
  }, [])
  useAccessChange(world, refresh)

  const refreshCredits = useCallback(() => {
    listCredits().then(setCredits, (e: Error) => setError(e.message))
  }, [])
  useEffect(() => {
    refreshCredits()
    return world ? world.subscribe('wallet', refreshCredits) : onAccountEvent('wallet', refreshCredits)
  }, [world, refreshCredits])
  const count = invites.length + credits.length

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
        // Credits are news once: they stay in the open menu and are gone after it closes.
        if (next && credits.length) seeCredits(credits[0].id).catch((e: Error) => setError(e.message))
        if (!next) setCredits([])
      }}
    >
      <Hint text="Notifications">
        <PopoverTrigger asChild>
          <Button
            variant="outline" size="icon" className={`relative ${className ?? ''}`}
            aria-label={count ? `Notifications: ${count} new` : 'Notifications'}
          >
            <BellIcon />
            {count > 0 && (
              <span className="absolute -top-1 -right-1 grid h-4 min-w-4 place-items-center rounded-full bg-destructive px-1 text-[10px] font-medium text-white tabular-nums">
                {count}
              </span>
            )}
          </Button>
        </PopoverTrigger>
      </Hint>
      <PopoverContent align="end">
        <PopoverTitle>Notifications</PopoverTitle>
        {!count && !error && <p className="text-xs text-muted-foreground">Nothing new.</p>}
        {credits.map((credit) => (
          <div key={credit.id} className="flex items-start gap-2 border-t pt-2.5">
            <CoinsIcon className="mt-0.5 size-4 shrink-0 text-emerald-600 dark:text-emerald-400" />
            <div className="grid gap-1">
              <p>
                {credit.kind === 'welcome' ? 'Welcome! You got ' : `${entryTitle(credit)}: `}
                <strong className="font-medium tabular-nums">{credit.tokens.toLocaleString('en')} tokens</strong>
                {credit.kind === 'welcome' ? ' to try AI builds.' : ' added.'}
              </p>
              <p className="text-xs text-muted-foreground">
                {new Date(credit.createdAt).toLocaleString('en')} · balance {credit.balanceAfter.toLocaleString('en')}
              </p>
            </div>
          </div>
        ))}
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
