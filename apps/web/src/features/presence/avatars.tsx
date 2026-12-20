import { useEffect, useState } from 'react'
import { cn } from 'cn'
import type { Attention } from '@/world/events'
import type { Person } from '@/world/people'
import type { World } from '@/world/world'
import { Hint } from '@/components/hint'

const MAX_SHOWN = 4

export function usePeople(world: World | null) {
  const [people, setPeople] = useState<Person[]>([])
  const [attention, setAttention] = useState<Attention | null>(null)
  useEffect(() => {
    if (!world) return
    const unsubscribe = [world.subscribe('people', setPeople), world.subscribe('attention', setAttention)]
    return () => unsubscribe.forEach((stop) => stop())
  }, [world])
  return { people, attention }
}

interface Props {
  world: World
  people: Person[]
  attention: Attention | null
}

/** Who else is in the project. The first click goes to a person, the second one follows them. */
export function Avatars({ world, people, attention }: Props) {
  if (!people.length) return null
  return (
    <ul aria-label="People in the project" className="flex h-8 items-center -space-x-1.5">
      {people.slice(0, MAX_SHOWN).map((person) => {
        const state = attention?.userId === person.userId ? attention : null
        const action = state?.following ? 'Stop following' : state ? 'Follow' : 'Go to'
        return (
          <li key={person.userId}>
            <Hint text={`${action} ${person.name}`} side="bottom">
              <button
                type="button" aria-label={`${action} ${person.name}`}
                style={{ backgroundColor: person.color }}
                className={cn(
                  'grid size-8 cursor-pointer place-items-center rounded-full border-2 border-background text-xs font-semibold text-white uppercase outline-none focus-visible:ring-3 focus-visible:ring-ring',
                  state?.following && 'ring-2 ring-foreground',
                )}
                onClick={() => world.visit(person.userId)}
              >
                {[...person.name].slice(0, 2).join('')}
              </button>
            </Hint>
          </li>
        )
      })}
      {people.length > MAX_SHOWN && (
        <Hint text={people.slice(MAX_SHOWN).map((p) => p.name).join(', ')} side="bottom">
          <li className="grid size-8 place-items-center rounded-full border-2 border-background bg-muted text-xs font-semibold">
            +{people.length - MAX_SHOWN}
          </li>
        </Hint>
      )}
    </ul>
  )
}
