import { useMemo, useState } from 'react'
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { Loader2, Rocket } from 'lucide-react'
import { toast } from 'sonner'

import { Field, PageHeader, errMsg } from '@/components/common'
import { Button } from '@/components/ui/button'
import { Card, CardContent, CardDescription, CardHeader, CardTitle } from '@/components/ui/card'
import { Input, Textarea } from '@/components/ui/input'
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from '@/components/ui/select'
import { api } from '@/lib/api'

interface Blueprint {
  id: string
  label: string
  description: string
  theme_name: string
  prompt_profile: string
  target_market: string
  daily_publish_count: number
  image_style: string
}

export default function Blueprints() {
  const qc = useQueryClient()
  const list = useQuery({
    queryKey: ['blueprints'],
    queryFn: () => api.get<{ items: Blueprint[] }>('/blueprints'),
  })
  const items = list.data?.items ?? []
  const [blueprint, setBlueprint] = useState('')
  const [domain, setDomain] = useState('')
  const [name, setName] = useState('')
  const [cta, setCta] = useState('')
  const [keywords, setKeywords] = useState('')

  const selected = useMemo(() => items.find((b) => b.id === blueprint), [items, blueprint])

  const apply = useMutation({
    mutationFn: () =>
      api.post('/blueprints/apply', {
        blueprint,
        domain,
        name,
        cta_url: cta,
        keywords,
      }),
    onSuccess: async (res: any) => {
      toast.success(`Site ${res.site?.domain} created · ${res.keywords_inserted ?? 0} keywords · ${res.topics ?? 0} topics`)
      await qc.invalidateQueries({ queryKey: ['sites'] })
      setDomain('')
      setName('')
      setKeywords('')
    },
    onError: (e) => toast.error(errMsg(e)),
  })

  return (
    <div>
      <PageHeader title="Site blueprints" description="One-click cold start for a differentiated SEO site." />
      <div className="grid gap-6 lg:grid-cols-2">
        <Card>
          <CardHeader>
            <CardTitle>Apply blueprint</CardTitle>
            <CardDescription>Creates the site, imports keywords with auto-cluster, seeds topic hubs, and starts drip publishing.</CardDescription>
          </CardHeader>
          <CardContent className="space-y-4">
            <Field label="Blueprint">
              <Select value={blueprint} onValueChange={setBlueprint}>
                <SelectTrigger>
                  <SelectValue placeholder="Choose a pack" />
                </SelectTrigger>
                <SelectContent>
                  {items.map((b) => (
                    <SelectItem key={b.id} value={b.id}>
                      {b.label}
                    </SelectItem>
                  ))}
                </SelectContent>
              </Select>
            </Field>
            {selected && (
              <p className="rounded-md bg-muted p-3 text-sm text-muted-foreground">
                {selected.description}
                <br />
                theme={selected.theme_name} · profile={selected.prompt_profile} · daily={selected.daily_publish_count} · style=
                {selected.image_style}
              </p>
            )}
            <Field label="Domain">
              <Input value={domain} onChange={(e) => setDomain(e.target.value)} placeholder="example.com" />
            </Field>
            <Field label="Site name">
              <Input value={name} onChange={(e) => setName(e.target.value)} placeholder="Optional display name" />
            </Field>
            <Field label="CTA URL">
              <Input value={cta} onChange={(e) => setCta(e.target.value)} placeholder="https://..." />
            </Field>
            <Field label="Keywords" hint="One per line. Auto-cluster + blacklist applied.">
              <Textarea rows={10} value={keywords} onChange={(e) => setKeywords(e.target.value)} placeholder={'剧名官网\n剧名在线版\n...'} />
            </Field>
            <Button
              disabled={!blueprint || !domain || apply.isPending}
              onClick={() => apply.mutate()}
            >
              {apply.isPending ? <Loader2 className="animate-spin" /> : <Rocket />} Launch site
            </Button>
          </CardContent>
        </Card>
        <Card>
          <CardHeader>
            <CardTitle>Pack catalog</CardTitle>
          </CardHeader>
          <CardContent className="space-y-3">
            {items.map((b) => (
              <div key={b.id} className="rounded-lg border p-3">
                <div className="font-medium">{b.label}</div>
                <div className="text-xs text-muted-foreground">{b.id}</div>
                <p className="mt-1 text-sm text-muted-foreground">{b.description}</p>
              </div>
            ))}
          </CardContent>
        </Card>
      </div>
    </div>
  )
}
