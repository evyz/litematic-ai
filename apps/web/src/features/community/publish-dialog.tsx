import { useEffect, useState, type FormEvent } from 'react'
import { UploadIcon } from 'lucide-react'
import { useNavigate } from 'react-router'
import { Hint } from '@/components/hint'
import { Button } from '@/components/ui/button'
import {
  Dialog, DialogContent, DialogDescription, DialogFooter, DialogHeader, DialogTitle, DialogTrigger,
} from '@/components/ui/dialog'
import { Input } from '@/components/ui/input'
import { Label } from '@/components/ui/label'
import { Switch } from '@/components/ui/switch'
import { Textarea } from '@/components/ui/textarea'
import { publish, type MapDetails } from '@/lib/api'
import type { World } from '@/world/world'

// The same limits as in the API.
const MAX_TITLE = 100
const MAX_DESCRIPTION = 1000

interface Props {
  map: MapDetails
  version: number
  world: World
  disabled: boolean
}

export function PublishDialog({ disabled, ...props }: Props) {
  const [open, setOpen] = useState(false)
  const [pending, setPending] = useState(false)
  return (
    <Dialog open={open} onOpenChange={(next) => !pending && setOpen(next)}>
      <Hint text="Publish to the community">
        <DialogTrigger asChild>
          <Button size="icon-sm" variant="ghost" aria-label={`Publish version ${props.version}`} disabled={disabled}>
            <UploadIcon />
          </Button>
        </DialogTrigger>
      </Hint>
      <DialogContent>
        <DialogHeader>
          <DialogTitle>Publish version {props.version}</DialogTitle>
          <DialogDescription>
            Everyone will see this version and can copy it. Later changes of the project stay private.
          </DialogDescription>
        </DialogHeader>
        <PublishForm {...props} pending={pending} setPending={setPending} />
      </DialogContent>
    </Dialog>
  )
}

type FormProps = Omit<Props, 'disabled'> & { pending: boolean; setPending: (pending: boolean) => void }

// Unmounts with the dialog, so every opening takes a new picture.
function PublishForm({ map, version, world, pending, setPending }: FormProps) {
  const navigate = useNavigate()
  const [title, setTitle] = useState(map.name)
  const [description, setDescription] = useState('')
  const [picture, setPicture] = useState<{ blob: Blob; url: string } | null>(null)
  const [withPicture, setWithPicture] = useState(true)
  const [error, setError] = useState<string | null>(null)

  useEffect(() => {
    let url: string | undefined
    let closed = false
    world.takePicture().then((blob) => {
      if (closed) return
      url = URL.createObjectURL(blob)
      setPicture({ blob, url })
    }, (e: Error) => !closed && setError(e.message))
    return () => {
      closed = true
      if (url) URL.revokeObjectURL(url)
    }
  }, [world])

  const submit = async (e: FormEvent) => {
    e.preventDefault()
    setPending(true)
    setError(null)
    try {
      const { id } = await publish(map.id, version, title.trim(), description.trim(), withPicture && picture ? picture.blob : null)
      await navigate(`/community/${id}`)
    } catch (e) {
      setError((e as Error).message)
    } finally {
      setPending(false)
    }
  }

  return (
    <form onSubmit={submit} className="grid gap-4">
      <div className="grid gap-2">
        <Label htmlFor="publication-title">Title</Label>
        <Input
          id="publication-title" value={title} maxLength={MAX_TITLE} required disabled={pending}
          onChange={(e) => setTitle(e.target.value)}
        />
      </div>
      <div className="grid gap-2">
        <Label htmlFor="publication-description">Description</Label>
        <Textarea
          id="publication-description" value={description} maxLength={MAX_DESCRIPTION} disabled={pending}
          className="max-h-40" placeholder="Optional" onChange={(e) => setDescription(e.target.value)}
        />
      </div>
      <div className="grid gap-2">
        <div className="flex items-center justify-between">
          <Label htmlFor="publication-picture">Picture</Label>
          <Switch id="publication-picture" checked={withPicture} disabled={pending} onCheckedChange={setWithPicture} />
        </div>
        {withPicture && (
          <>
            <div className="aspect-video overflow-hidden rounded-lg border bg-muted">
              {picture && <img src={picture.url} alt="The project as it is on the screen" className="size-full object-cover" />}
            </div>
            <p className="text-xs text-muted-foreground">
              This is the project as you see it now, with changes made after the version. For another view, close this
              window and move the camera.
            </p>
          </>
        )}
      </div>
      {error && <p role="alert" className="text-sm text-destructive">{error}</p>}
      <DialogFooter>
        <Button type="submit" disabled={!title.trim() || pending}>{pending ? 'Publishing…' : 'Publish'}</Button>
      </DialogFooter>
    </form>
  )
}
