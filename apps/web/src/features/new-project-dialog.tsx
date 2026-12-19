import { useState, type DragEvent, type FormEvent } from 'react'
import { cn } from 'cn'
import { FileBoxIcon, PlusIcon, UploadIcon } from 'lucide-react'
import { useNavigate } from 'react-router'
import { Alert, AlertDescription } from '@/components/ui/alert'
import { Button } from '@/components/ui/button'
import {
  Dialog, DialogContent, DialogDescription, DialogFooter, DialogHeader, DialogTitle, DialogTrigger,
} from '@/components/ui/dialog'
import { Input } from '@/components/ui/input'
import { Label } from '@/components/ui/label'
import { createMap } from '@/lib/api'

const EXTENSION = '.litematic'
const MAX_SIZE = 32 * 1024 * 1024 // same limit as in the API
const MAX_NAME_LENGTH = 100

export function NewProjectDialog() {
  const [open, setOpen] = useState(false)
  const [pending, setPending] = useState(false)

  return (
    // The dialog stays open while the file is being imported.
    <Dialog open={open} onOpenChange={(next) => !pending && setOpen(next)}>
      <DialogTrigger asChild>
        <Button><PlusIcon /> New project</Button>
      </DialogTrigger>
      <DialogContent>
        <DialogHeader>
          <DialogTitle>New project</DialogTitle>
          <DialogDescription>The build is imported from a Litematica schematic.</DialogDescription>
        </DialogHeader>
        <NewProjectForm pending={pending} setPending={setPending} />
      </DialogContent>
    </Dialog>
  )
}

interface FormProps {
  pending: boolean
  setPending: (pending: boolean) => void
}

// Unmounts with the dialog, so every opening starts with an empty form.
function NewProjectForm({ pending, setPending }: FormProps) {
  const navigate = useNavigate()
  const [name, setName] = useState('')
  const [file, setFile] = useState<File | null>(null)
  const [error, setError] = useState<string | null>(null)

  const chooseFile = (next: File | undefined) => {
    if (!next || pending) return
    if (!next.name.toLowerCase().endsWith(EXTENSION)) {
      setError(`Choose a ${EXTENSION} file`)
      return
    }
    if (next.size > MAX_SIZE) {
      setError('The file is larger than 32 MB')
      return
    }
    setError(null)
    setFile(next)
    if (!name.trim()) setName(next.name.slice(0, -EXTENSION.length).slice(0, MAX_NAME_LENGTH))
  }

  const submit = async (e: FormEvent) => {
    e.preventDefault()
    if (!file) return
    setPending(true)
    setError(null)
    try {
      const map = await createMap(name.trim(), file)
      await navigate(`/projects/${map.id}`)
    } catch (e) {
      setError((e as Error).message)
    } finally {
      setPending(false)
    }
  }

  return (
    <form onSubmit={submit} className="grid gap-4">
      <div className="grid gap-2">
        <Label htmlFor="project-name">Name</Label>
        <Input
          id="project-name" value={name} maxLength={MAX_NAME_LENGTH} required disabled={pending}
          onChange={(e) => setName(e.target.value)}
        />
      </div>
      <FileDropzone file={file} disabled={pending} onFile={chooseFile} />
      {error && (
        <Alert variant="destructive">
          <AlertDescription>{error}</AlertDescription>
        </Alert>
      )}
      <DialogFooter>
        <Button type="submit" disabled={!file || !name.trim() || pending}>
          {pending ? 'Importing…' : 'Create project'}
        </Button>
      </DialogFooter>
    </form>
  )
}

interface DropzoneProps {
  file: File | null
  disabled: boolean
  onFile: (file: File | undefined) => void
}

function FileDropzone({ file, disabled, onFile }: DropzoneProps) {
  const [over, setOver] = useState(false)

  const drop = (e: DragEvent) => {
    e.preventDefault()
    setOver(false)
    onFile(e.dataTransfer.files[0])
  }

  return (
    <label
      onDragOver={(e) => {
        e.preventDefault() // otherwise the browser opens the dropped file
        setOver(true)
      }}
      onDragLeave={() => setOver(false)}
      onDrop={drop}
      className={cn(
        'grid cursor-pointer justify-items-center gap-2 rounded-lg border border-dashed px-4 py-8 text-center text-sm',
        'transition-colors hover:bg-accent/50 has-focus-visible:border-ring has-focus-visible:ring-3 has-focus-visible:ring-ring/50',
        over && 'border-primary bg-accent',
        disabled && 'pointer-events-none opacity-50',
      )}
    >
      <input
        type="file" accept={EXTENSION} className="sr-only" disabled={disabled} aria-label="Schematic file"
        onChange={(e) => {
          onFile(e.target.files?.[0])
          e.target.value = '' // lets the same file be chosen again
        }}
      />
      {file ? <FileBoxIcon className="size-6" /> : <UploadIcon className="size-6 text-muted-foreground" />}
      {file ? (
        <span className="max-w-full font-medium break-all">
          {file.name} <span className="text-muted-foreground">({Math.ceil(file.size / 1024)} KB)</span>
        </span>
      ) : (
        <span>Drop a {EXTENSION} file here or click to choose</span>
      )}
    </label>
  )
}
