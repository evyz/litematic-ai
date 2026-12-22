import { ArrowLeftIcon } from 'lucide-react'
import { Link, useSearchParams } from 'react-router'
import { Tabs, TabsContent, TabsList, TabsTrigger } from '@/components/ui/tabs'
import { Publications } from '@/features/community/publications'
import { PublishedPacks } from '@/features/packs/published-packs'

export function CommunityPage() {
  const [params, setParams] = useSearchParams()
  const tab = params.get('tab') === 'textures' ? 'textures' : 'builds'
  return (
    <main className="mx-auto w-full max-w-5xl space-y-6 p-4 sm:p-8">
      <Link className="inline-flex items-center gap-2 text-sm text-muted-foreground hover:text-foreground" to="/">
        <ArrowLeftIcon size={16} /> Projects
      </Link>
      <header>
        <h1 className="text-2xl font-semibold">Community</h1>
        <p className="text-muted-foreground">
          {tab === 'builds'
            ? 'Look at builds of others and copy the ones you like. Publish yours from the Versions tab of a project.'
            : 'Texture packs of others. Use one to see every map with it. Publish yours from Texture pack in the viewer settings.'}
        </p>
      </header>
      <Tabs value={tab} onValueChange={(next) => setParams(next === 'builds' ? {} : { tab: next }, { replace: true })}>
        <TabsList>
          <TabsTrigger value="builds">Builds</TabsTrigger>
          <TabsTrigger value="textures">Textures</TabsTrigger>
        </TabsList>
        <TabsContent value="builds" className="pt-2">
          <Publications empty="Nothing is published yet." />
        </TabsContent>
        <TabsContent value="textures" className="pt-2">
          <PublishedPacks empty="No texture packs are published yet." />
        </TabsContent>
      </Tabs>
    </main>
  )
}
