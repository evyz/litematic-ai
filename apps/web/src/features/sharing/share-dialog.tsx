import { useCallback, useState, type FormEvent } from 'react'
import { UsersIcon, XIcon } from 'lucide-react'
import { Link, useNavigate } from 'react-router'
import { Button } from '@/components/ui/button'
import { Dialog, DialogContent, DialogDescription, DialogHeader, DialogTitle, DialogTrigger } from '@/components/ui/dialog'
import { Input } from '@/components/ui/input'
import { Label } from '@/components/ui/label'
import { getMembers, invite, removeMember, revokeInvite, type MapDetails, type Members } from '@/lib/api'
import type { World } from '@/world/world'
import { timeLeft } from './invites-button'
import { useAccessChange } from './use-access'

interface Props {
  map: MapDetails
  world: World
  className?: string
}

export function ShareDialog({ map, world, className }: Props) {
  return (
    <Dialog>
      <DialogTrigger asChild>
        <Button variant="outline" className={className}><UsersIcon /> {map.mine ? 'Share' : 'People'}</Button>
      </DialogTrigger>
      <DialogContent>
        <DialogHeader>
          <DialogTitle className="truncate pr-6">{map.name}</DialogTitle>
          <DialogDescription>
            {map.mine ? 'People you invite can edit the build and have their own AI chats.' : 'People who can edit this build.'}
          </DialogDescription>
        </DialogHeader>
        <People map={map} world={world} />
      </DialogContent>
    </Dialog>
  )
}

function People({ map, world }: Props) {
  const navigate = useNavigate()
  const [people, setPeople] = useState<Members | null>(null)
  const [name, setName] = useState('')
  const [message, setMessage] = useState<{ text: string; error: boolean } | null>(null)
  const [pending, setPending] = useState(false)

  const refresh = useCallback(() => {
    getMembers(map.id).then(setPeople, (e: Error) => setMessage({ text: e.message, error: true }))
  }, [map.id])
  useAccessChange(world, refresh)

  const run = async (action: () => Promise<string | null>) => {
    setPending(true)
    setMessage(null)
    try {
      const text = await action()
      if (text) setMessage({ text, error: false })
      refresh()
    } catch (e) {
      setMessage({ text: (e as Error).message, error: true })
    } finally {
      setPending(false)
    }
  }

  const submit = (e: FormEvent) => {
    e.preventDefault()
    const nickname = name.trim()
    void run(async () => {
      await invite(map.id, nickname)
      setName('')
      return `${nickname} has 24 hours to accept the invite.`
    })
  }

  return (
    <div className="grid min-w-0 gap-4">
      {map.mine && (
        <form onSubmit={submit} className="grid gap-2">
          <Label htmlFor="nickname">Nickname</Label>
          <div className="flex gap-2">
            <Input
              id="nickname" value={name} maxLength={30} required autoComplete="off" disabled={pending}
              onChange={(e) => setName(e.target.value)}
            />
            <Button type="submit" disabled={pending || !name.trim()}>Invite</Button>
          </div>
          <p className="text-xs text-muted-foreground">Enter the exact nickname. People see theirs in the profile.</p>
        </form>
      )}
      {message && (
        <p role={message.error ? 'alert' : 'status'} className={message.error ? 'text-sm text-destructive' : 'text-sm'}>{message.text}</p>
      )}
      <ul className="grid max-h-64 gap-1 overflow-y-auto text-sm">
        {people?.members.map((person) => {
          const me = person.id === people.me
          return (
            <Row
              key={person.id} name={me ? `${person.name} (you)` : person.name} profile={person.name} details={person.owner ? 'Owner' : 'Editor'}
              action={person.owner ? undefined : me ? 'Leave' : map.mine ? 'Remove' : undefined} disabled={pending}
              onAction={() => void run(async () => {
                await removeMember(map.id, person.id)
                if (me) await navigate('/')
                return null
              })}
            />
          )
        })}
        {people?.invites.map((sent) => (
          <Row
            key={sent.id} name={sent.name} details={`Invited, expires ${timeLeft(sent.expiresAt)}`} action="Take back"
            disabled={pending}
            onAction={() => void run(async () => {
              await revokeInvite(map.id, sent.id)
              return null
            })}
          />
        ))}
      </ul>
    </div>
  )
}

interface RowProps {
  name: string
  /** Name of the user whose public profile the name opens. */
  profile?: string
  details: string
  action?: string
  disabled: boolean
  onAction: () => void
}

function Row({ name, profile, details, action, disabled, onAction }: RowProps) {
  return (
    <li className="flex min-h-9 items-center gap-2 rounded-md border px-3 py-1">
      {profile ? (
        <Link to={`/u/${encodeURIComponent(profile)}`} className="min-w-0 flex-1 truncate font-medium underline-offset-4 hover:underline">{name}</Link>
      ) : (
        <span className="min-w-0 flex-1 truncate font-medium">{name}</span>
      )}
      <span className="text-xs text-muted-foreground">{details}</span>
      {action && (
        <Button size="xs" variant="ghost" aria-label={`${action}: ${name}`} disabled={disabled} onClick={onAction}>
          <XIcon /> {action}
        </Button>
      )}
    </li>
  )
}
