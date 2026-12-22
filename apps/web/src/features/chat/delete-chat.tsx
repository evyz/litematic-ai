import { useState } from 'react'
import { Trash2Icon } from 'lucide-react'
import { Hint } from '@/components/hint'
import { Button } from '@/components/ui/button'
import {
  Dialog, DialogContent, DialogDescription, DialogFooter, DialogHeader, DialogTitle, DialogTrigger,
} from '@/components/ui/dialog'
import type { Chat } from '@/lib/api'

export function DeleteChat({ chat, onDelete }: { chat: Chat; onDelete: () => Promise<void> }) {
  const [open, setOpen] = useState(false)
  const [pending, setPending] = useState(false)
  const [error, setError] = useState<string | null>(null)

  const remove = async () => {
    setPending(true)
    setError(null)
    try {
      await onDelete()
      setOpen(false)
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
      <Hint text="Delete chat">
        <DialogTrigger asChild>
          <Button size="icon-sm" variant="ghost" aria-label="Delete chat"><Trash2Icon /></Button>
        </DialogTrigger>
      </Hint>
      <DialogContent showCloseButton={false}>
        <DialogHeader>
          <DialogTitle className="[overflow-wrap:anywhere]">Delete {chat.title}?</DialogTitle>
          <DialogDescription>
            The chat disappears for everyone in the project. Builds already placed on the map stay. Unfinished
            requests are canceled and their tokens come back, paid ones stay in the wallet history.
          </DialogDescription>
        </DialogHeader>
        {error && <p role="alert" className="text-sm text-destructive">{error}</p>}
        <DialogFooter>
          <Button variant="outline" disabled={pending} onClick={() => setOpen(false)}>Cancel</Button>
          <Button variant="destructive" disabled={pending} onClick={() => void remove()}>
            {pending ? 'Deleting…' : 'Delete chat'}
          </Button>
        </DialogFooter>
      </DialogContent>
    </Dialog>
  )
}
