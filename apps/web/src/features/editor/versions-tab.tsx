import { useEffect, useState } from 'react'
import { DownloadIcon } from 'lucide-react'
import { Button } from '@/components/ui/button'
import { createVersion, downloadVersion, listVersions, type Version } from '@/lib/api'
import type { Editor } from './use-editor'

const time = new Intl.DateTimeFormat('en', { dateStyle: 'medium', timeStyle: 'short' })

export function VersionsTab({ editor, mapName }: { editor: Editor; mapName: string }) {
  const { mapId, pending, run, setMessage } = editor
  const [versions, setVersions] = useState<Version[] | null>(null)

  useEffect(() => {
    const abort = new AbortController()
    listVersions(mapId, abort.signal).then(setVersions, (e: Error) => {
      if (!abort.signal.aborted) setMessage({ text: e.message, error: true })
    })
    return () => abort.abort()
  }, [mapId, setMessage])

  const download = async (number: number) => {
    const url = URL.createObjectURL(await downloadVersion(mapId, number))
    const link = document.createElement('a')
    link.href = url
    link.download = `${mapName} v${number}.litematic`
    link.click()
    URL.revokeObjectURL(url)
    return null
  }

  const exportFile = () => run(async () => {
    const version = await createVersion(mapId)
    setVersions((old) => [version, ...(old ?? [])])
    await download(version.number)
    return `Version ${version.number} is ready`
  })

  return (
    <div className="grid gap-3 p-px">
      <Button disabled={pending} onClick={() => void exportFile()}><DownloadIcon /> Export .litematic</Button>
      <p className="text-xs text-muted-foreground">Saves the build as it looks now and downloads the file.</p>
      <ol className="grid gap-1">
        {versions?.map(({ number, kind, size, createdAt }) => (
          <li key={number} className="flex items-center justify-between gap-2 rounded-md border px-2 py-1.5 text-xs">
            <div>
              <p className="font-medium">Version {number}{kind !== 'export' && ' · imported file'}</p>
              <p className="text-muted-foreground tabular-nums">
                {time.format(new Date(createdAt))} · {Math.ceil(size / 1024).toLocaleString('en')} KB
              </p>
            </div>
            <Button
              size="icon-sm" variant="ghost" aria-label={`Download version ${number}`} disabled={pending}
              onClick={() => void run(() => download(number))}
            >
              <DownloadIcon />
            </Button>
          </li>
        ))}
      </ol>
    </div>
  )
}
