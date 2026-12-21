import { useState, type FormEvent } from 'react'
import { PencilIcon } from 'lucide-react'
import { Hint } from '@/components/hint'
import { Button } from '@/components/ui/button'
import { Dialog, DialogContent, DialogFooter, DialogHeader, DialogTitle, DialogTrigger } from '@/components/ui/dialog'
import { Input } from '@/components/ui/input'
import { renameMap, type MapSummary } from '@/lib/api'

const MAX_NAME_LENGTH = 100 // same limit as in the API

interface Props {
  map: MapSummary
  onRenamed: () => void
}

export function RenameProject({ map, onRenamed }: Props) {
  const [open, setOpen] = useState(false)
  const [name, setName] = useState('')
  const [pending, setPending] = useState(false)
  const [error, setError] = useState<string | null>(null)

  const submit = async (e: FormEvent) => {
    e.preventDefault()
    setPending(true)
    setError(null)
    try {
      await renameMap(map.id, name.trim())
      setOpen(false)
      onRenamed()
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
        setName(map.name)
        setError(null)
      }}
    >
      <Hint text="Rename">
        <DialogTrigger asChild>
          <Button variant="ghost" size="icon" aria-label={`Rename ${map.name}`}><PencilIcon /></Button>
        </DialogTrigger>
      </Hint>
      <DialogContent aria-describedby={undefined}>
        <DialogHeader><DialogTitle>Rename project</DialogTitle></DialogHeader>
        <form onSubmit={submit} className="grid gap-4">
          <Input
            aria-label="Project name" value={name} maxLength={MAX_NAME_LENGTH} required disabled={pending}
            onChange={(e) => setName(e.target.value)}
          />
          {error && <p role="alert" className="text-sm text-destructive">{error}</p>}
          <DialogFooter>
            <Button type="submit" disabled={!name.trim() || name.trim() === map.name || pending}>
              {pending ? 'Saving…' : 'Save'}
            </Button>
          </DialogFooter>
        </form>
      </DialogContent>
    </Dialog>
  )
}
