import { ArrowLeftIcon } from 'lucide-react'
import { Link } from 'react-router'
import { Publications } from '@/features/community/publications'

export function CommunityPage() {
  return (
    <main className="mx-auto w-full max-w-5xl space-y-6 p-4 sm:p-8">
      <Link className="inline-flex items-center gap-2 text-sm text-muted-foreground hover:text-foreground" to="/">
        <ArrowLeftIcon size={16} /> Projects
      </Link>
      <header>
        <h1 className="text-2xl font-semibold">Community</h1>
        <p className="text-muted-foreground">Look at builds of others and copy the ones you like. Publish yours from the Versions tab of a project.</p>
      </header>
      <Publications empty="Nothing is published yet." />
    </main>
  )
}
