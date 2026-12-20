import { useEffect, useRef, useState } from 'react'
import { getSpending, timeZone, type DaySpending } from '@/lib/api'
import { Hint } from '@/components/hint'

const tones = [
  'bg-muted ring-1 ring-inset ring-foreground/5',
  'bg-[#9be9a8] dark:bg-[#0e4429]',
  'bg-[#40c463] dark:bg-[#006d32]',
  'bg-[#30a14e] dark:bg-[#26a641]',
  'bg-[#216e39] dark:bg-[#39d353]',
]
const month = new Intl.DateTimeFormat('en', { month: 'short' })
const fullDate = new Intl.DateTimeFormat('en', { dateStyle: 'long' })
const steps: Record<string, number> = { ArrowLeft: -7, ArrowRight: 7, ArrowDown: 1, ArrowUp: -1 }
const keyOf = (d: Date) => [d.getFullYear(), d.getMonth() + 1, d.getDate()].map(n => String(n).padStart(2, '0')).join('-')

function lastYear() {
  const now = new Date()
  return Array.from({ length: 365 }, (_, i) =>
    new Date(now.getFullYear(), now.getMonth(), now.getDate() + i - 364, 12))
}

interface Props {
  /** Loads the days again when it changes. */
  spent: number
  /** Days that are loaded already, for the profile of another user. */
  rows?: DaySpending[]
}

export function SpendingCalendar({ spent, rows: given }: Props) {
  const [days, setDays] = useState(lastYear)
  const [values, setValues] = useState<Map<string, number>>()
  const [error, setError] = useState('')
  const [selected, setSelected] = useState(364)
  const scroll = useRef<HTMLDivElement>(null)

  useEffect(() => {
    const now = new Date()
    const midnight = new Date(now.getFullYear(), now.getMonth(), now.getDate() + 1)
    const timer = setTimeout(() => setDays(lastYear()), midnight.getTime() - now.getTime() + 100)
    return () => clearTimeout(timer)
  }, [days])

  useEffect(() => {
    if (given) {
      setValues(new Map(given.map(row => [row.day, row.tokens])))
      return
    }
    const controller = new AbortController()
    getSpending(timeZone(), controller.signal).then(rows => {
      if (controller.signal.aborted) return
      setValues(new Map(rows.map(row => [row.day, row.tokens])))
      setError('')
    }).catch((e: Error) => {
      if (!controller.signal.aborted) setError(e.message)
    })
    return () => controller.abort()
  }, [spent, days, given])

  const loaded = !!values && !error
  useEffect(() => {
    if (scroll.current) scroll.current.scrollLeft = scroll.current.scrollWidth
  }, [loaded, days])

  if (!loaded) return <p className="text-sm text-muted-foreground">{error || 'Loading token activity…'}</p>
  const counts = days.map(day => values.get(keyOf(day)) ?? 0)
  const peak = Math.max(1, ...counts)
  const total = counts.reduce((a, b) => a + b, 0)
  const offset = (days[0].getDay() + 6) % 7
  const label = (i: number) => fullDate.format(days[i]) + ' · ' + counts[i].toLocaleString('en') + ' tokens spent'

  return (
    <section className="space-y-4 rounded-xl border bg-card p-4 sm:p-5" aria-label="Daily token spending">
      <header className="flex flex-wrap items-baseline justify-between gap-1">
        <h2 className="font-semibold">Token activity</h2>
        <p className="text-sm text-muted-foreground">{total.toLocaleString('en')} tokens spent in the last 365 days</p>
      </header>
      <div className="flex gap-2 text-xs text-muted-foreground">
        <div className="grid shrink-0 grid-rows-7 gap-[3px] pt-[23px] pb-1">
          {['Mon', '', 'Wed', '', 'Fri', '', 'Sun'].map((name, i) => <span className="h-3 leading-3" key={i}>{name}</span>)}
        </div>
        <div className="min-w-0 flex-1 overflow-x-auto" ref={scroll}>
          <div className="grid min-w-[795px] gap-[3px] p-1" style={{ gridTemplateColumns: 'repeat(53, 1fr)', gridTemplateRows: '16px repeat(7, 12px)' }}>
            {days.map((day, i) => {
              const column = Math.floor((offset + i) / 7) + 1
              if (day.getDate() !== 1 || column > 51) return null
              return <span key={keyOf(day)} style={{ gridColumn: column + ' / span 3', gridRow: 1 }}>{month.format(day)}</span>
            })}
            {days.map((day, i) => (
              <Hint key={keyOf(day)} text={label(i)}>
                <button
                  aria-label={label(i)}
                  tabIndex={i === selected ? 0 : -1}
                  className={'cursor-pointer rounded-[3px] ' + tones[Math.ceil(4 * counts[i] / peak)] +
                    (i === selected ? ' outline-1 outline-offset-1 outline-foreground' : '')}
                  style={{ gridColumn: Math.floor((offset + i) / 7) + 1, gridRow: (offset + i) % 7 + 2 }}
                  onMouseEnter={() => setSelected(i)}
                  onClick={() => setSelected(i)}
                  onFocus={() => setSelected(i)}
                  onKeyDown={e => {
                    if (!steps[e.key]) return
                    e.preventDefault()
                    const buttons = e.currentTarget.parentElement?.querySelectorAll('button')
                    buttons?.[i + steps[e.key]]?.focus()
                  }}
                />
              </Hint>
            ))}
          </div>
        </div>
      </div>
      <footer className="flex flex-wrap items-center justify-between gap-2 text-xs">
        <span className="tabular-nums" aria-live="polite">{label(selected)}</span>
        <div className="flex items-center gap-1 text-muted-foreground">
          Less {tones.map(tone => <span key={tone} className={'size-3 rounded-[3px] ' + tone} />)} More
        </div>
      </footer>
    </section>
  )
}
