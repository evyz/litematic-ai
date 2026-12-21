import { useEffect, useState } from 'react'
import { DownloadIcon, EarthIcon } from 'lucide-react'
import { Link } from 'react-router'
import { Hint } from '@/components/hint'
import { Button } from '@/components/ui/button'
import { createVersion, downloadVersion, listVersions, type MapDetails, type Version } from '@/lib/api'
import { PublishDialog } from '@/features/community/publish-dialog'
import { saveFile } from '@/lib/save-file'
import type { World } from '@/world/world'
import type { Editor } from './use-editor'

const time = new Intl.DateTimeFormat('en', { dateStyle: 'medium', timeStyle: 'short' })

export function VersionsTab({ editor, map, world }: { editor: Editor; map: MapDetails; world: World }) {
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
    saveFile(await downloadVersion(mapId, number), `${map.name} v${number}.litematic`)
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
        {versions?.map(({ number, kind, size, createdAt, publicationId }) => (
          <li key={number} className="flex items-center justify-between gap-2 rounded-md border px-2 py-1.5 text-xs">
            <div className="mr-auto">
              <p className="font-medium">Version {number}{kind !== 'export' && ' · imported file'}</p>
              <p className="text-muted-foreground tabular-nums">
                {time.format(new Date(createdAt))} · {Math.ceil(size / 1024).toLocaleString('en')} KB
              </p>
            </div>
            {publicationId ? (
              <Hint text="Published, open its page">
                <Button asChild size="icon-sm" variant="ghost" aria-label={`Version ${number} in the community`}>
                  <Link to={`/community/${publicationId}`}><EarthIcon className="text-primary" /></Link>
                </Button>
              </Hint>
            ) : map.mine && (
              <PublishDialog map={map} version={number} world={world} disabled={pending} />
            )}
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
