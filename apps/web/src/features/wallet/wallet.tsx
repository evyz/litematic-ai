import { useCallback, useEffect, useRef, useState } from 'react'
import { CoinsIcon } from 'lucide-react'
import { Button } from '@/components/ui/button'
import { Popover, PopoverContent, PopoverTrigger } from '@/components/ui/popover'
import { Link } from "react-router"
import { onAccountEvent } from '@/lib/account-events'
import { createPayment, getWallet, type Wallet } from '@/lib/api'
import type { World } from '@/world/world'

export function useWallet(world: World | null) {
  const [wallet, setWallet] = useState<Wallet>()
  const [error, setError] = useState('')
  const sequence = useRef(0)
  const refresh = useCallback(async () => {
    const id = ++sequence.current
    try {
      const data = await getWallet()
      if (id !== sequence.current) return
      setWallet(data)
      setError('')
    } catch (e) {
      if (id === sequence.current) setError((e as Error).message)
    }
  }, [])

  useEffect(() => {
    void refresh()
    if (!world) {
      const stop = onAccountEvent('wallet', () => void refresh())
      return () => {
        sequence.current++
        stop()
      }
    }
    const stop = world?.subscribe('wallet', refresh)
    const reconnect = world?.subscribe('connection', (status) => {
      if (status === 'online') void refresh()
    })
    return () => {
      sequence.current++
      stop?.()
      reconnect?.()
    }
  }, [world, refresh])
  return { wallet, error, refresh }
}

const format = (n: number) => n.toLocaleString('en')

export function TopUp() {
  const [message, setMessage] = useState('')
  async function topUp() {
    const tab = window.open('about:blank', '_blank')
    if (!tab) return setMessage('Allow pop-ups to top up.')
    tab.opener = null
    setMessage('')
    try {
      tab.location.replace((await createPayment()).url)
    } catch (e) {
      tab.close()
      setMessage((e as Error).message)
    }
  }

  return (
    <div>
      <Button size="sm" onClick={topUp}>Top up</Button>
      {message && <p role="alert" className="text-xs text-destructive">{message}</p>}
    </div>
  )
}

export function WalletMenu({ wallet, error, refresh }: ReturnType<typeof useWallet>) {
  return (
    <Popover>
      <PopoverTrigger asChild>
        <Button size="xs" variant="outline" className="tabular-nums" aria-label="Token balance">
          <CoinsIcon /> {wallet ? format(wallet.balance) : error ? 'Unavailable' : '…'}
        </Button>
      </PopoverTrigger>
      <PopoverContent align="end" className="block p-3 text-xs tabular-nums">
        {error && (
          <div role="alert" className="mb-2 flex items-center justify-between gap-2 text-destructive">
            {error} <Button size="xs" variant="outline" onClick={() => void refresh()}>Retry</Button>
          </div>
        )}
        {wallet && <>
          <p className="flex justify-between">Available <strong>{format(wallet.balance - wallet.reserved)}</strong></p>
          <p className="flex justify-between">Reserved <span>{format(wallet.reserved)}</span></p>
          <div className="mt-2 flex items-center justify-between">
            {wallet.topUpEnabled && <TopUp />}
            <Link className="underline" to="/profile">Full history</Link>
          </div>
          <h3 className="mt-3 border-t pt-2 font-medium">History</h3>
          <ol className="max-h-52 overflow-y-auto">
            {!wallet.entries.length && <li>No transactions yet</li>}
            {wallet.entries.map((entry, index) => (
              <li key={index} className="py-1">
                <div className="flex justify-between">
                  {entry.kind === 'topup' ? 'Top up' : 'Generation'}
                  <strong>{entry.tokens > 0 && '+'}{format(entry.tokens)}</strong>
                </div>
                <div className="text-muted-foreground">
                  {new Date(entry.createdAt).toLocaleString('en')} · {format(entry.balanceAfter)} left
                </div>
              </li>
            ))}
          </ol>
        </>}
      </PopoverContent>
    </Popover>
  )
}
