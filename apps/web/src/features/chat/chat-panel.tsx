import { useEffect, useRef, useState, type ReactNode } from 'react'
import { cn } from 'cn'
import {
  ArrowLeftIcon, ArrowUpIcon, BoxIcon, ChevronDownIcon, ChevronUpIcon, LoaderCircleIcon, PlusIcon, ThumbsDownIcon,
  ThumbsUpIcon, XIcon,
} from 'lucide-react'
import { Button } from '@/components/ui/button'
import { Textarea } from '@/components/ui/textarea'
import type { Generation, Job } from '@/lib/api'
import { WalletMenu } from '../wallet/wallet'
import { BuildPreviewDialog } from './build-preview-dialog'
import { DeleteChat } from './delete-chat'
import type { Chats } from './use-chats'
import { Hint } from '@/components/hint'

/** The server does not take a request with less, see minBudget there. */
const MIN_TOKENS = 6000

interface Props {
  chats: Chats
  mapId: string
  onPlace: (generationId: string) => void
}

export function ChatPanel({ chats, mapId, onPlace }: Props) {
  const [composing, setComposing] = useState(false)
  const { openId, open, queue, error, select } = chats
  const { wallet, error: walletError, refresh } = chats.wallet
  const low = !wallet || wallet.balance - wallet.reserved < MIN_TOKENS
  const inChat = openId !== null || composing
  const busy = open?.generations.some((g) => g.status === 'queued' || g.status === 'running') ?? false

  const leave = () => {
    setComposing(false)
    select(null)
  }

  return (
    <section aria-label="AI chats" className="flex h-full w-80 max-w-full flex-col gap-3 rounded-lg border bg-background/90 p-3 backdrop-blur-sm">
      <header className="relative flex items-center gap-1">
        {inChat && (
          <Button size="icon-sm" variant="ghost" aria-label="All chats" onClick={leave}><ArrowLeftIcon /></Button>
        )}
        <h2 className="mr-auto min-w-0 truncate text-sm font-medium">
          {openId ? (open?.title ?? 'Loading…') : composing ? 'New chat' : 'AI chats'}
        </h2>
        {open?.mine && openId === open.id && <DeleteChat chat={open} onDelete={() => chats.remove(open.id)} />}
        <WalletMenu {...chats.wallet} />
        {!composing && (
          <Button
            size="xs" variant={inChat ? 'ghost' : 'default'}
            onClick={() => {
              select(null)
              setComposing(true)
            }}
          >
            <PlusIcon /> New chat
          </Button>
        )}
      </header>

      {!queue.online && (
        <p className="rounded-md border border-amber-400/40 px-2 py-1.5 text-xs text-amber-400">
          The AI is off. Requests wait in the queue until Ollama and the ai service are running.
        </p>
      )}

      <div className="min-h-0 flex-1 overflow-y-auto">
        {inChat
          ? <Messages chats={chats} onPlace={onPlace} />
          : <ChatList chats={chats} mapId={mapId} />}
      </div>

      {error && <p role="alert" className="text-xs text-destructive">{error}</p>}
      {open && !open.mine && (
        <p className="text-xs text-muted-foreground">
          Only {open.author} can write here. You can place the builds or start your own chat.
        </p>
      )}
      {!wallet && walletError && (
        <div role="alert" className="flex items-center justify-between gap-2 text-xs text-destructive">
          Could not load the balance: {walletError}
          <Button size="xs" variant="outline" onClick={() => void refresh()}>Retry</Button>
        </div>
      )}
      {inChat && (!openId || open?.mine) && (
        <Composer
          key={openId ?? 'new'} disabled={low || busy || chats.sending}
          placeholder={!wallet ? (walletError ? 'The balance is needed to send' : 'Checking balance...') : low ? `Top up to ${MIN_TOKENS.toLocaleString('en')} available tokens to send` : busy ? 'Wait for the answer, or start a new chat' : openId ? 'What should be changed?' : 'For example: a small oak tree'}
          onSend={async (prompt) => {
            const ok = await chats.send(prompt)
            if (ok) setComposing(false)
            return ok
          }}
        />
      )}
    </section>
  )
}

function ChatList({ chats: { chats, queue, select, move, cancel }, mapId }: { chats: Chats; mapId: string }) {
  if (!chats) return <p className="text-xs text-muted-foreground">Loading…</p>
  const waiting = queue.jobs.filter((j) => j.status === 'queued')
  const authors = [...new Set(chats.map((c) => c.author))] // own chats come first
  const statusOf = (chatId: string) => queue.jobs.find((j) => j.chatId === chatId)?.status
  return (
    <div className="grid gap-4">
      {queue.jobs.length > 0 && (
        <div className="grid gap-1">
          <h3 className="text-xs font-medium text-muted-foreground">Your queue</h3>
          <ol className="grid gap-1">
            {queue.jobs.map((job) => {
              const place = waiting.indexOf(job)
              return (
                <li key={job.id} className="flex items-center gap-1 rounded-md border py-1 pr-1 pl-2 text-xs">
                  <div className="mr-auto min-w-0">
                    <Hint text={job.prompt} side="bottom"><p className="truncate font-medium">{job.prompt}</p></Hint>
                    <p className="truncate text-muted-foreground">
                      {job.status === 'running' ? 'Generating…' : placeText(job)}
                      {job.mapId !== mapId && ` · ${job.mapName}`}
                    </p>
                  </div>
                  {place >= 0 && waiting.length > 1 && (
                    <>
                      <Hint text="Generate earlier">
                        <Button size="icon-xs" variant="ghost" aria-label={`Move up: ${job.prompt}`} disabled={place === 0} onClick={() => move(job.id, -1)}>
                          <ChevronUpIcon />
                        </Button>
                      </Hint>
                      <Hint text="Generate later">
                        <Button size="icon-xs" variant="ghost" aria-label={`Move down: ${job.prompt}`} disabled={place === waiting.length - 1} onClick={() => move(job.id, 1)}>
                          <ChevronDownIcon />
                        </Button>
                      </Hint>
                    </>
                  )}
                  <Hint text="Cancel">
                    <Button size="icon-xs" variant="ghost" aria-label={`Cancel: ${job.prompt}`} onClick={() => void cancel(job.id)}>
                      <XIcon />
                    </Button>
                  </Hint>
                </li>
              )
            })}
          </ol>
        </div>
      )}
      {chats.length ? (
        authors.map((author) => {
          const own = chats.filter((c) => c.author === author)
          return (
            <section key={author} className="grid gap-1">
              {/* Nothing to tell apart while the user is alone. */}
              {(authors.length > 1 || !own[0]!.mine) && (
                <h3 className="truncate text-xs font-medium text-muted-foreground">{own[0]!.mine ? 'Your chats' : author}</h3>
              )}
              <ul>
                {own.map(({ id, title }) => (
                  <li key={id}>
                    <button type="button" onClick={() => select(id)} className="flex w-full items-center gap-2 rounded-md px-2 py-1.5 text-left text-sm hover:bg-muted">
                      <span className="min-w-0 flex-1 truncate">{title}</span>
                      {statusOf(id) === 'running' && <LoaderCircleIcon aria-label="Generating" className="size-3.5 shrink-0 animate-spin" />}
                      {statusOf(id) === 'queued' && <span className="shrink-0 text-xs text-muted-foreground">In queue</span>}
                    </button>
                  </li>
                ))}
              </ul>
            </section>
          )
        })
      ) : (
        <p className="text-xs text-muted-foreground">Describe a tree, a house or a tower in a new chat, and place the result on the map.</p>
      )}
    </div>
  )
}

const placeText = ({ ahead }: Job) => (ahead === 0 ? 'Next in the queue' : `In queue, ${ahead} ahead`)

function Messages({ chats, onPlace }: { chats: Chats; onPlace: (id: string) => void }) {
  const { open, openId, queue, cancel, send, rate } = chats
  const end = useRef<HTMLDivElement>(null)
  const last = open?.generations.at(-1)
  useEffect(() => {
    // Not returned: in new browsers it is a promise, and React would take it for a cleanup.
    void end.current?.scrollIntoView({ block: 'end' })
  }, [last?.id, last?.status])

  if (!openId) return <p className="text-xs text-muted-foreground">Any language works. Say what to build, its size and materials.</p>
  if (!open) return <p className="text-xs text-muted-foreground">Loading…</p>
  return (
    <div className="grid gap-3 text-sm">
      {open.generations.map((g) => (
        <div key={g.id} className="grid gap-2">
          <p className="ml-6 justify-self-end rounded-lg bg-muted px-3 py-2 break-words whitespace-pre-wrap select-text">{g.prompt}</p>
          <Answer
            generation={g} job={queue.jobs.find((j) => j.id === g.id)} online={queue.online}
            onCancel={open.mine ? () => void cancel(g.id) : undefined} onPlace={() => onPlace(g.id)}
            onRetry={open.mine && g === last ? () => void send(g.prompt) : undefined}
            onRate={open.mine ? (rating) => void rate(g.id, rating) : undefined}
          />
        </div>
      ))}
      <div ref={end} />
    </div>
  )
}

interface AnswerProps {
  generation: Generation
  job?: Job
  online: boolean
  /** Only for the author, like onRetry. */
  onCancel?: () => void
  onPlace: () => void
  onRetry?: () => void
  onRate?: (rating: -1 | 0 | 1) => void
}

function Answer({ generation: g, job, online, onCancel, onPlace, onRetry, onRate }: AnswerProps) {
  const retry = onRetry && <Button size="xs" variant="outline" onClick={onRetry}>Try again</Button>
  const cancel = onCancel && <Button size="xs" variant="ghost" onClick={onCancel}>Cancel</Button>
  switch (g.status) {
    case 'queued':
      return <Status text={online ? (job ? placeText(job) : 'In queue') : 'Waiting for the AI'}>{cancel}</Status>
    case 'running':
      return (
        <Status text={<>Generating… <Elapsed since={g.startedAt!} /></>} icon={<LoaderCircleIcon className="size-4 animate-spin" />}>
          {cancel}
        </Status>
      )
    case 'done': {
      const seconds = (Date.parse(g.finishedAt!) - Date.parse(g.startedAt!)) / 1000
      return (
        <div className="grid min-w-0 grid-cols-1 justify-items-start gap-1.5">
          <BuildPreviewDialog id={g.id} />
          <Button size="sm" onClick={onPlace}><BoxIcon /> Place on the map</Button>
          <div className="flex items-center gap-1">
            <Hint text={`${g.model}, ${g.attempts} attempts`} side="bottom">
              <p className="mr-1 w-fit text-xs text-muted-foreground tabular-nums">
                {seconds.toFixed(0)} s · {(g.inputTokens + g.outputTokens).toLocaleString('en')} tokens
              </p>
            </Hint>
            <Rating rating={g.rating} onRate={onRate} />
          </div>
        </div>
      )
    }
    case 'failed':
      return <Status text={g.error} error>{retry}</Status>
    case 'canceled':
      return <Status text="Canceled">{retry}</Status>
  }
}

const RATINGS = [
  { value: 1, icon: ThumbsUpIcon, label: 'Good build', mark: 'text-green-500 hover:text-green-500' },
  { value: -1, icon: ThumbsDownIcon, label: 'Bad build', mark: 'text-destructive hover:text-destructive' },
] as const

/** The author rates a build, the others only see the rating. Rated requests are collected for the evals. */
function Rating({ rating, onRate }: { rating: -1 | 0 | 1; onRate?: (rating: -1 | 0 | 1) => void }) {
  return RATINGS.map(({ value, icon: Icon, label, mark }) => {
    const chosen = rating === value
    if (!onRate) return chosen && <Icon key={value} aria-label={label} className={cn('size-3', mark)} />
    return (
      <Hint key={value} text={chosen ? 'Take back the rating' : label} side="bottom">
        <Button
          size="icon-xs" variant="ghost" aria-label={label} aria-pressed={chosen}
          className={cn(chosen ? mark : 'text-muted-foreground')} onClick={() => onRate(chosen ? 0 : value)}
        >
          <Icon className={cn(chosen && 'fill-current')} />
        </Button>
      </Hint>
    )
  })
}

function Status({ text, icon, error, children }: { text: ReactNode; icon?: ReactNode; error?: boolean; children?: ReactNode }) {
  return (
    <div className={cn('flex items-center gap-2 text-xs', error ? 'text-destructive' : 'text-muted-foreground')}>
      {icon}
      <span className="mr-auto tabular-nums">{text}</span>
      {children}
    </div>
  )
}

function Elapsed({ since }: { since: string }) {
  const [now, setNow] = useState(Date.now)
  useEffect(() => {
    const timer = setInterval(() => setNow(Date.now()), 1000)
    return () => clearInterval(timer)
  }, [])
  return <>{Math.max(0, Math.floor((now - Date.parse(since)) / 1000))} s</>
}

interface ComposerProps {
  disabled: boolean
  placeholder: string
  onSend: (prompt: string) => Promise<boolean>
}

function Composer({ disabled, placeholder, onSend }: ComposerProps) {
  const [text, setText] = useState('')
  const submit = async () => {
    const prompt = text.trim()
    if (!prompt || disabled) return
    if (await onSend(prompt)) setText('')
  }
  return (
    <form
      className="flex items-end gap-2"
      onSubmit={(e) => {
        e.preventDefault()
        void submit()
      }}
    >
      <Textarea
        aria-label="Request" autoFocus rows={2} maxLength={2000} className="max-h-40 min-h-0 resize-none"
        value={text} placeholder={placeholder} disabled={disabled} onChange={(e) => setText(e.target.value)}
        onKeyDown={(e) => {
          if (e.key !== 'Enter' || e.shiftKey || e.nativeEvent.isComposing) return
          e.preventDefault()
          void submit()
        }}
      />
      <Button type="submit" size="icon" aria-label="Send" disabled={disabled || !text.trim()}><ArrowUpIcon /></Button>
    </form>
  )
}
