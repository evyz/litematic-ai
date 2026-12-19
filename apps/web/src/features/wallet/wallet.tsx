import { useCallback, useEffect, useRef, useState } from 'react'
import { CoinsIcon } from 'lucide-react'
import { Button } from '@/components/ui/button'
import { Link } from "react-router"
import { createPayment, endSession, getToken, getWallet, type Wallet } from '@/lib/api'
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
      let socket: WebSocket
      let timer: ReturnType<typeof setTimeout>
      let closed = false
      let delay = 1000
      const connect = () => {
        socket = new WebSocket(location.origin.replace(/^http/, 'ws') + '/ws')
        socket.onopen = () => socket.send(JSON.stringify({ type: 'auth', token: getToken() }))
        socket.onmessage = (event) => {
          const message = JSON.parse(event.data)
          if (message.type === 'error' && message.code === 'unauthorized') endSession()
          if (message.type === 'wallet') {
            delay = 1000
            void refresh()
          }
        }
        socket.onclose = () => {
          if (!closed) timer = setTimeout(connect, delay)
          delay = Math.min(delay * 2, 15000)
        }
      }
      connect()
      return () => {
        closed = true
        sequence.current++
        clearTimeout(timer)
        socket.close()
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
    <details className="text-xs tabular-nums">
      <summary className="flex cursor-pointer items-center gap-1 rounded-md border px-2 py-1" aria-label="Token balance">
        <CoinsIcon size={14} />{wallet ? format(wallet.balance) : error ? 'Retry' : '…'}
      </summary>
      <div className="absolute right-0 top-full z-20 mt-2 w-full rounded-lg border bg-background p-3 shadow-lg">
        {error && <button onClick={refresh}>{error} · Retry</button>}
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
      </div>
    </details>
  )
}
