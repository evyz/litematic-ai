import { useState } from 'react'
import { Trash2Icon } from 'lucide-react'
import { Button } from '@/components/ui/button'
import {
  Dialog, DialogContent, DialogDescription, DialogFooter, DialogHeader, DialogTitle, DialogTrigger,
} from '@/components/ui/dialog'
import { deleteMap, type MapSummary } from '@/lib/api'
import { Hint } from '@/components/hint'

interface Props {
  map: MapSummary
  className?: string
  onDeleted: () => void
}

export function DeleteProject({ map, className, onDeleted }: Props) {
  const [open, setOpen] = useState(false)
  const [pending, setPending] = useState(false)
  const [error, setError] = useState<string | null>(null)

  const remove = async () => {
    setPending(true)
    setError(null)
    try {
      await deleteMap(map.id)
      setOpen(false)
      onDeleted()
    } catch (e) {
      setError((e as Error).message)
    } finally {
      setPending(false)
    }
  }

  return (
    <Dialog
      open={open}
      onOpenChange={(next) => {
        if (pending) return
        setOpen(next)
        setError(null)
      }}
    >
      <Hint text="Delete">
        <DialogTrigger asChild>
          <Button variant="ghost" size="icon" className={className} aria-label={`Delete ${map.name}`}>
            <Trash2Icon />
          </Button>
        </DialogTrigger>
      </Hint>
      <DialogContent showCloseButton={false}>
        <DialogHeader>
          <DialogTitle className="[overflow-wrap:anywhere]">Delete {map.name}?</DialogTitle>
          <DialogDescription>
            The build, its history, versions and AI chats will be gone for everyone in the project. This cannot be undone.
            To keep the build, export and download a version first. Published versions stay in the community until you
            unpublish them. Paid AI requests stay in the wallet history.
          </DialogDescription>
        </DialogHeader>
        {error && <p role="alert" className="text-destructive">{error}</p>}
        <DialogFooter>
          <Button variant="outline" disabled={pending} onClick={() => setOpen(false)}>Cancel</Button>
          <Button variant="destructive" disabled={pending} onClick={() => void remove()}>
            {pending ? 'Deleting…' : 'Delete project'}
          </Button>
        </DialogFooter>
      </DialogContent>
    </Dialog>
  )
}
