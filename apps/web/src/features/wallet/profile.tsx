import { useEffect, useState } from 'react'
import { ArrowLeftIcon, CircleUserRoundIcon, CoinsIcon, ExternalLinkIcon } from 'lucide-react'
import { Link } from 'react-router'
import { Button } from '@/components/ui/button'
import { Label } from '@/components/ui/label'
import { Switch } from '@/components/ui/switch'
import { Tabs, TabsContent, TabsList, TabsTrigger } from '@/components/ui/tabs'
import { entryTitle, getSettings, getWallet, saveSettings, type WalletHistory, type Settings, type Wallet, type WalletEntry } from '@/lib/api'
import { SpendingCalendar } from './spending-calendar'
import { TopUp, useWallet } from './wallet'

const number = (n: number) => n.toLocaleString('en')
const date = new Intl.DateTimeFormat('en', { dateStyle: 'medium', timeStyle: 'medium' })

export function AccountBar() {
  const { wallet, error } = useWallet(null)
  return (
    <div className="flex flex-wrap items-center gap-2">
      <Button variant="outline" asChild>
        <Link to="/profile">
          <CircleUserRoundIcon /> Profile
          <span className="flex items-center gap-1 border-l pl-2 tabular-nums">
            <CoinsIcon /> {wallet ? number(wallet.balance) : error ? 'Unavailable' : '…'}
          </span>
        </Link>
      </Button>
      {wallet?.topUpEnabled && <TopUp />}
    </div>
  )
}

export function ProfilePage() {
  const { wallet, error, refresh } = useWallet(null)
  return (
    <main className="mx-auto w-full max-w-5xl space-y-6 p-4 sm:p-8">
      <Link className="inline-flex items-center gap-2 text-sm text-muted-foreground hover:text-foreground" to="/">
        <ArrowLeftIcon size={16} /> Projects
      </Link>
      <header className="flex items-center justify-between gap-3">
        <div className="min-w-0">
          <h1 className="text-2xl font-semibold">Profile</h1>
          <p className="truncate text-muted-foreground">{wallet?.name}</p>
        </div>
        {wallet?.topUpEnabled && <TopUp />}
      </header>
      {error && <p role="alert">{error} <Button variant="outline" onClick={refresh}>Retry</Button></p>}
      {!wallet && !error && <p>Loading balance…</p>}
      {wallet && <>
        <dl className="grid grid-cols-2 gap-3 tabular-nums sm:grid-cols-4">
          <div className="col-span-2 rounded-xl bg-primary p-5 text-primary-foreground">
            <dt className="flex items-center gap-2 text-sm"><CoinsIcon size={16} /> Token balance</dt>
            <dd className="my-2 text-3xl font-semibold">{number(wallet.balance)}</dd>
            <dd className="text-sm">{number(wallet.balance - wallet.reserved)} available · {number(wallet.reserved)} reserved</dd>
          </div>
          {([['Total added', wallet.added], ['Total spent', wallet.spent]] as const).map(([label, amount]) => (
            <div key={label} className="rounded-xl border bg-card p-5">
              <dt className="text-sm text-muted-foreground">{label}</dt>
              <dd className="my-2 text-2xl font-semibold">{number(amount)}</dd>
              <dd className="text-sm text-muted-foreground">All time</dd>
            </div>
          ))}
        </dl>
        <SpendingCalendar spent={wallet.spent} />
        <PublicSettings name={wallet.name} />
        <HistoryTabs wallet={wallet} />
      </>}
    </main>
  )
}

/** What others see on the public profile. */
function PublicSettings({ name }: { name: string }) {
  const [settings, setSettings] = useState<Settings | null>(null)
  const [error, setError] = useState('')

  useEffect(() => {
    getSettings().then(setSettings, (e: Error) => setError(e.message))
  }, [])

  const change = async (showSpending: boolean) => {
    if (!settings) return
    const old = settings
    setSettings({ ...settings, showSpending })
    setError('')
    try {
      setSettings(await saveSettings({ ...settings, showSpending }))
    } catch (e) {
      setSettings(old)
      setError((e as Error).message)
    }
  }

  return (
    <section className="space-y-3 rounded-xl border bg-card p-4 sm:p-5" aria-label="Public profile">
      <header className="flex flex-wrap items-baseline justify-between gap-2">
        <h2 className="font-semibold">Public profile</h2>
        <Link to={`/u/${encodeURIComponent(name)}`} className="inline-flex items-center gap-1 text-sm text-muted-foreground hover:text-foreground">
          See it as others do <ExternalLinkIcon size={14} />
        </Link>
      </header>
      <div className="flex items-start justify-between gap-4">
        <div className="space-y-1">
          <Label htmlFor="show-spending">Show spent tokens</Label>
          <p className="text-sm text-muted-foreground">Others see the total and the activity calendar. Balance and history stay private.</p>
        </div>
        <Switch
          id="show-spending" disabled={!settings} checked={settings?.showSpending ?? false}
          onCheckedChange={(checked) => void change(checked)}
        />
      </div>
      {error && <p role="alert" className="text-sm text-destructive">{error}</p>}
    </section>
  )
}

/** Spending and credits are apart: spending has prompts and usage, credits only the amount. */
function HistoryTabs({ wallet }: { wallet: Wallet }) {
  const [tab, setTab] = useState<WalletHistory>('spending')
  // A change of the wallet loads the history again.
  const key = `${wallet.entries[0]?.id}:${wallet.balance}`
  return (
    <section className="space-y-3">
      <Tabs value={tab} onValueChange={(next) => setTab(next as WalletHistory)}>
        <header className="flex flex-wrap items-center justify-between gap-2">
          <h2 className="text-lg font-semibold">Transaction history</h2>
          <TabsList>
            <TabsTrigger value="spending">Spending</TabsTrigger>
            <TabsTrigger value="credits">Top-ups</TabsTrigger>
          </TabsList>
        </header>
        <TabsContent value="spending"><HistoryList key={key} history="spending" /></TabsContent>
        <TabsContent value="credits"><HistoryList key={key} history="credits" /></TabsContent>
      </Tabs>
    </section>
  )
}

function HistoryList({ history }: { history: WalletHistory }) {
  const [entries, setEntries] = useState<WalletEntry[] | null>(null)
  const [more, setMore] = useState(false)
  const [loading, setLoading] = useState(false)
  const [error, setError] = useState('')
  async function load(before?: string) {
    setLoading(true)
    setError('')
    try {
      const page = await getWallet(before, history)
      setEntries((rows) => before ? [...(rows ?? []), ...page.entries] : page.entries)
      setMore(page.hasMore)
    } catch (e) {
      setError((e as Error).message)
    } finally {
      setLoading(false)
    }
  }
  useEffect(() => {
    void load()
  }, [])

  const empty = history === 'credits' ? 'No top-ups yet' : 'Nothing spent yet'
  return (
    <div className="space-y-3">
      <ol className="divide-y rounded-xl border bg-card text-sm">
        {!entries && !error && <li className="p-6 text-center text-muted-foreground">Loading…</li>}
        {entries?.length === 0 && <li className="p-6 text-center text-muted-foreground">{empty}</li>}
        {entries?.map((row) => {
          const credit = row.kind !== 'generation'
          return (
            <li key={row.id} className="flex flex-wrap justify-between gap-3 p-4">
              <div className="min-w-40 flex-1 space-y-1">
                <p className="font-medium [overflow-wrap:anywhere]">{credit ? entryTitle(row) : row.project}</p>
                {/* TODO: Link each generation to its original chat when chat deep links are available. */}
                {!credit && <>
                  <p className="whitespace-pre-wrap [overflow-wrap:anywhere]">{row.prompt}</p>
                  <p className="text-xs text-muted-foreground">
                    {number(row.inputTokens + row.outputTokens)} tokens used · {number(row.inputTokens)} input · {number(row.outputTokens)} output
                  </p>
                </>}
                <time className="block text-xs text-muted-foreground" dateTime={row.createdAt}>{date.format(new Date(row.createdAt))}</time>
              </div>
              <div className="text-right tabular-nums">
                <strong className={credit ? 'text-emerald-600 dark:text-emerald-400' : ''}>
                  {credit && '+'}{number(row.tokens)}
                </strong>
                <p className="text-xs text-muted-foreground">Balance after · {number(row.balanceAfter)}</p>
              </div>
            </li>
          )
        })}
      </ol>
      {error && <p role="alert">{error} <Button variant="outline" onClick={() => void load(entries?.at(-1)?.id)}>Retry</Button></p>}
      {more && <Button variant="outline" disabled={loading} onClick={() => void load(entries?.at(-1)?.id)}>{loading ? 'Loading…' : 'Load older transactions'}</Button>}
    </div>
  )
}
