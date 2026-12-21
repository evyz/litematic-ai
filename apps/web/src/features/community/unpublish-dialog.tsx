import { useState } from 'react'
import { Button } from '@/components/ui/button'
import {
  Dialog, DialogContent, DialogDescription, DialogFooter, DialogHeader, DialogTitle, DialogTrigger,
} from '@/components/ui/dialog'
import { unpublish, type Publication } from '@/lib/api'

export function UnpublishDialog({ publication, onDone }: { publication: Publication; onDone: () => void }) {
  const [open, setOpen] = useState(false)
  const [pending, setPending] = useState(false)
  const [error, setError] = useState<string | null>(null)

  const remove = async () => {
    setPending(true)
    setError(null)
    try {
      await unpublish(publication.id)
      onDone()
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
      <DialogTrigger asChild><Button size="sm" variant="ghost">Unpublish</Button></DialogTrigger>
      <DialogContent showCloseButton={false}>
        <DialogHeader>
          <DialogTitle className="[overflow-wrap:anywhere]">Unpublish {publication.title}?</DialogTitle>
          <DialogDescription>
            It will disappear from the community. Copies that others have made stay with them, and so does your project.
          </DialogDescription>
        </DialogHeader>
        {error && <p role="alert" className="text-sm text-destructive">{error}</p>}
        <DialogFooter>
          <Button variant="outline" disabled={pending} onClick={() => setOpen(false)}>Cancel</Button>
          <Button variant="destructive" disabled={pending} onClick={() => void remove()}>
            {pending ? 'Unpublishing…' : 'Unpublish'}
          </Button>
        </DialogFooter>
      </DialogContent>
    </Dialog>
  )
}
