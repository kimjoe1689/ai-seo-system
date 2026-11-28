import { useEffect, useState } from 'react'
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { CheckCircle2, ExternalLink, Eye, EyeOff, KeyRound, Loader2, Pencil, Plus, Send, Trash2, XCircle } from 'lucide-react'
import { toast } from 'sonner'

import { EmptyRow, Field, PageHeader, StatusBadge, errMsg } from '@/components/common'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { Card, CardContent } from '@/components/ui/card'
import { Dialog, DialogContent, DialogDescription, DialogFooter, DialogHeader, DialogTitle } from '@/components/ui/dialog'
import { Input, Textarea } from '@/components/ui/input'
import { Label } from '@/components/ui/label'
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from '@/components/ui/select'
import { Switch } from '@/components/ui/switch'
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from '@/components/ui/table'
import { api } from '@/lib/api'
import type { Market, PromptProfile, Site, SiteInput, WebhookTestResult } from '@/lib/types'
import { siteURL } from '@/lib/utils'

function usePromptProfiles() {
  const { data } = useQuery({
    queryKey: ['prompt-profiles'],
    queryFn: () => api.get<{ items: PromptProfile[] }>('/prompt-profiles'),
    staleTime: Infinity,
  })
  return data?.items ?? []
}

const LANGUAGES = [
  ['en', 'English'],
  ['zh-CN', '简体中文'],
  ['zh-TW', '繁體中文'],
  ['ja', '日本語'],
  ['ko', '한국어'],
  ['es', 'Español'],
  ['fr', 'Français'],
  ['de', 'Deutsch'],
  ['pt', 'Português'],
  ['ru', 'Русский'],
  ['id', 'Bahasa Indonesia'],
  ['vi', 'Tiếng Việt'],
  ['th', 'ไทย'],
]

const THEME_INFO: Record<string, string> = {
  default: 'Clean blog, generic niches',
  magazine: 'Magazine cards with sidebar',
  'cinema-dark': 'Dark streaming style, hero + poster grid (global drama)',
  'wiki-guide': 'Drama wiki: sticky TOC + infobox (long-tail)',
  'editorial-minimal': 'Single-column serif reviews, no sidebar',
  'portal-grid': 'Dense news portal with hot list (CN drama)',
}

const MARKETS = [
  ['cn', 'China - Baidu / Bing CN'],
  ['global', 'Global - Google / Bing'],
] as const

const EMPTY: SiteInput = {
  domain: '',
  name: '',
  theme_name: 'default',
  prompt_profile: 'default',
  target_market: 'global',
  cta_title: '',
  cta_button_text: '',
  cta_url: '',
  tdk_title: '',
  tdk_description: '',
  tdk_keywords: '',
  language: 'en',
  google_analytics_id: '',
  indexnow_key: '',
  status: 'active',
  daily_publish_count: 3,
  auto_generate: true,
  push_indexnow: true,
  push_google: false,
  push_baidu: false,
  baidu_token: '',
  meta_pixel_id: '',
  tiktok_pixel_id: '',
  custom_head_code: '',
  auto_social: false,
  webhook_url: '',
  webhook_secret: '',
}

function randomSecret() {
  const bytes = new Uint8Array(24)
  crypto.getRandomValues(bytes)
  return Array.from(bytes, (b) => b.toString(16).padStart(2, '0')).join('')
}

function WebhookResult({ r }: { r: WebhookTestResult }) {
  return (
    <div
      className={`mt-2 space-y-1 rounded-md border px-3 py-2 text-xs ${
        r.ok ? 'border-emerald-300 bg-emerald-50 text-emerald-900' : 'border-red-300 bg-red-50 text-red-900'
      }`}
    >
      <div className="flex flex-wrap items-center gap-x-3 gap-y-1 font-medium">
        {r.ok ? <CheckCircle2 className="h-4 w-4" /> : <XCircle className="h-4 w-4" />}
        <span>{r.status_code ? `HTTP ${r.status_code}` : 'No response'}</span>
        <span className="font-normal">{r.duration_ms} ms</span>
        <span className="font-normal">{r.signed ? 'signed' : 'unsigned'}</span>
        <span className="font-mono font-normal opacity-70">{r.delivery_id}</span>
      </div>
      {r.error && !r.ok && <p className="break-all">{r.error}</p>}
      {r.response && <pre className="max-h-24 overflow-auto whitespace-pre-wrap break-all font-mono">{r.response}</pre>}
      {!r.ok && r.status_code === 404 && (
        <p>n8n: activate the workflow for /webhook/…, or click "Listen for test event" when using /webhook-test/….</p>
      )}
    </div>
  )
}

function SiteDialog({ site, open, onOpenChange }: { site: Site | null; open: boolean; onOpenChange: (o: boolean) => void }) {
  const qc = useQueryClient()
  const [form, setForm] = useState<SiteInput>(EMPTY)
  const themes = useQuery({ queryKey: ['themes'], queryFn: () => api.get<{ items: string[] }>('/themes') })
  const profiles = usePromptProfiles()

  useEffect(() => {
    if (open) setForm(site ? { ...site } : EMPTY)
  }, [open, site])

  const profile = profiles.find((p) => p.id === (form.prompt_profile || 'default'))
  const chooseProfile = (id: string) => {
    const p = profiles.find((x) => x.id === id)
    setForm((f) => ({ ...f, prompt_profile: id, ...(p?.market ? { target_market: p.market } : {}) }))
  }

  const set = <K extends keyof SiteInput>(k: K, v: SiteInput[K]) => setForm((f) => ({ ...f, [k]: v }))

  const save = useMutation({
    mutationFn: () => (site ? api.put<Site>(`/sites/${site.id}`, form) : api.post<Site>('/sites', form)),
    onSuccess: () => {
      toast.success(site ? 'Site updated' : 'Site created')
      qc.invalidateQueries({ queryKey: ['sites'] })
      onOpenChange(false)
    },
    onError: (e) => toast.error(errMsg(e)),
  })

  const [hookResult, setHookResult] = useState<WebhookTestResult | null>(null)
  const [showSecret, setShowSecret] = useState(false)
  useEffect(() => {
    if (open) {
      setHookResult(null)
      setShowSecret(false)
    }
  }, [open])
  // Sends the values currently in the form, so they can be checked before saving.
  const testHook = useMutation({
    mutationFn: () =>
      api.post<WebhookTestResult>(`/sites/${site!.id}/test-webhook`, {
        webhook_url: form.webhook_url ?? '',
        webhook_secret: form.webhook_secret ?? '',
      }),
    onSuccess: (r) => {
      setHookResult(r)
      if (r.ok) toast.success(`Webhook answered HTTP ${r.status_code}`)
      else toast.error(r.status_code ? `Webhook answered HTTP ${r.status_code}` : 'Webhook unreachable')
    },
    onError: (e) => {
      setHookResult(null)
      toast.error(errMsg(e))
    },
  })

  const themeOptions = themes.data?.items?.length ? themes.data.items : ['default']

  return (
    <Dialog open={open} onOpenChange={onOpenChange}>
      <DialogContent className="max-w-2xl">
        <DialogHeader>
          <DialogTitle>{site ? `Edit ${site.domain}` : 'Add site'}</DialogTitle>
          <DialogDescription>
            Point the domain&apos;s DNS at this server. Requests are routed by the HTTP Host header.
          </DialogDescription>
        </DialogHeader>

        <div className="grid gap-4 sm:grid-cols-2">
          <Field label="Domain" hint="e.g. example.com (no scheme, no path)">
            <Input value={form.domain ?? ''} onChange={(e) => set('domain', e.target.value)} placeholder="example.com" />
          </Field>
          <Field label="Site name">
            <Input value={form.name ?? ''} onChange={(e) => set('name', e.target.value)} />
          </Field>
          <Field label="Theme" hint={THEME_INFO[form.theme_name ?? ''] ?? 'Custom theme'}>
            <Select value={form.theme_name} onValueChange={(v) => set('theme_name', v)}>
              <SelectTrigger>
                <SelectValue />
              </SelectTrigger>
              <SelectContent>
                {themeOptions.map((t) => (
                  <SelectItem key={t} value={t}>
                    {t}
                  </SelectItem>
                ))}
              </SelectContent>
            </Select>
          </Field>
          <Field label="Content language" hint="Language the AI writes in">
            <Select value={form.language} onValueChange={(v) => set('language', v)}>
              <SelectTrigger>
                <SelectValue />
              </SelectTrigger>
              <SelectContent>
                {LANGUAGES.map(([code, label]) => (
                  <SelectItem key={code} value={code}>
                    {label} ({code})
                  </SelectItem>
                ))}
              </SelectContent>
            </Select>
          </Field>
          <Field label="Content template (prompt profile)" hint={profile?.description} className="sm:col-span-2">
            <Select value={form.prompt_profile || 'default'} onValueChange={chooseProfile}>
              <SelectTrigger>
                <SelectValue />
              </SelectTrigger>
              <SelectContent>
                {(profiles.length ? profiles : [{ id: 'default', label: 'Generic SEO article' }]).map((p) => (
                  <SelectItem key={p.id} value={p.id}>
                    {p.label} <span className="text-muted-foreground">({p.id})</span>
                  </SelectItem>
                ))}
              </SelectContent>
            </Select>
          </Field>
          <Field label="Target market" hint="Steers prompts toward the search engines of that market">
            <Select value={form.target_market || 'global'} onValueChange={(v) => set('target_market', v as Market)}>
              <SelectTrigger>
                <SelectValue />
              </SelectTrigger>
              <SelectContent>
                {MARKETS.map(([v, label]) => (
                  <SelectItem key={v} value={v}>
                    {label}
                  </SelectItem>
                ))}
              </SelectContent>
            </Select>
          </Field>
          <Field label="Home page title (TDK)" className="sm:col-span-2">
            <Input value={form.tdk_title ?? ''} onChange={(e) => set('tdk_title', e.target.value)} />
          </Field>
          <Field label="Home page description" className="sm:col-span-2">
            <Textarea rows={2} value={form.tdk_description ?? ''} onChange={(e) => set('tdk_description', e.target.value)} />
          </Field>
          <Field label="Home page keywords" className="sm:col-span-2">
            <Input value={form.tdk_keywords ?? ''} onChange={(e) => set('tdk_keywords', e.target.value)} />
          </Field>
          <Field label="Google Analytics ID" hint="G-XXXXXXXXXX">
            <Input value={form.google_analytics_id ?? ''} onChange={(e) => set('google_analytics_id', e.target.value)} />
          </Field>
          <Field label="Articles per day" hint="Drip-fed evenly through the day">
            <Input
              type="number"
              min={0}
              max={500}
              value={form.daily_publish_count ?? 0}
              onChange={(e) => set('daily_publish_count', Number(e.target.value))}
            />
          </Field>
          <Field label="IndexNow key" hint="Auto-generated; served at /<key>.txt" className="sm:col-span-2">
            <Input value={form.indexnow_key ?? ''} onChange={(e) => set('indexnow_key', e.target.value)} />
          </Field>
        </div>

        <div className="grid gap-4 rounded-md border p-4 sm:grid-cols-2">
          <div className="sm:col-span-2">
            <p className="text-sm font-medium">Call-to-action card</p>
            <p className="text-xs text-muted-foreground">
              Injected by the theme at ~40% of every article and before the FAQ. Leave the URL empty to disable. UTM parameters
              are added automatically.
            </p>
          </div>
          <Field label="CTA title">
            <Input value={form.cta_title ?? ''} onChange={(e) => set('cta_title', e.target.value)} placeholder="想一口气看完全集？" />
          </Field>
          <Field label="Button text">
            <Input value={form.cta_button_text ?? ''} onChange={(e) => set('cta_button_text', e.target.value)} placeholder="立即观看" />
          </Field>
          <Field label="Target URL" className="sm:col-span-2">
            <Input value={form.cta_url ?? ''} onChange={(e) => set('cta_url', e.target.value)} placeholder="https://main-site.com/app" />
          </Field>
        </div>

        <div className="grid gap-4 rounded-md border p-4 sm:grid-cols-2">
          <div className="sm:col-span-2">
            <p className="text-sm font-medium">Distribution &amp; attribution</p>
            <p className="text-xs text-muted-foreground">
              Pixels fire PageView on every page, ViewContent on articles and Lead / ClickButton when a CTA is clicked. Visitor
              utm_source / utm_medium / utm_campaign and fbclid / ttclid / gclid are forwarded to the CTA link.
            </p>
          </div>
          <Field label="Meta (Facebook) pixel ID" hint="Numeric, e.g. 1234567890123456">
            <Input value={form.meta_pixel_id ?? ''} onChange={(e) => set('meta_pixel_id', e.target.value)} inputMode="numeric" />
          </Field>
          <Field label="TikTok pixel ID" hint="e.g. C1ABCDEF23456789XX">
            <Input value={form.tiktok_pixel_id ?? ''} onChange={(e) => set('tiktok_pixel_id', e.target.value)} />
          </Field>
          <Field
            label="Custom <head> code"
            hint="Inserted verbatim on public pages (Baidu Tongji, Clarity, verification tags). Not used in previews."
            className="sm:col-span-2"
          >
            <Textarea
              rows={3}
              className="font-mono text-xs"
              value={form.custom_head_code ?? ''}
              onChange={(e) => set('custom_head_code', e.target.value)}
              placeholder='<meta name="baidu-site-verification" content="...">'
            />
          </Field>
          <div className="flex items-center justify-between gap-3 sm:col-span-2">
            <div>
              <Label>Auto-generate social media pack after publishing</Label>
              <p className="text-xs text-muted-foreground">
                {form.target_market === 'cn'
                  ? 'Xiaohongshu note, Douyin / Channels script, Zhihu / Baijiahao post'
                  : 'TikTok / Shorts script, Reddit post, Pinterest pin, X thread'}{' '}
                (one LLM call per article)
              </p>
            </div>
            <Switch checked={Boolean(form.auto_social)} onCheckedChange={(v) => set('auto_social', v)} />
          </div>
          <Field
            label="Webhook URL"
            hint="POSTs article + social pack JSON on publish / when a pack is generated (n8n, Make, Zapier, Feishu, Telegram bots)"
            className="sm:col-span-2"
          >
            <div className="flex gap-2">
              <Input
                value={form.webhook_url ?? ''}
                onChange={(e) => {
                  set('webhook_url', e.target.value)
                  setHookResult(null)
                }}
                placeholder="https://n8n.example.com/webhook/ai-seo-publish"
              />
              <Button
                type="button"
                variant="outline"
                className="shrink-0"
                onClick={() => testHook.mutate()}
                disabled={!site || !form.webhook_url?.trim() || testHook.isPending}
                title={site ? 'POST a sample article.published event (test: true) to this URL' : 'Save the site first'}
              >
                {testHook.isPending ? <Loader2 className="animate-spin" /> : <Send />} 发送测试
              </Button>
            </div>
            {hookResult && <WebhookResult r={hookResult} />}
          </Field>
          <Field
            label="Webhook secret (optional)"
            hint="Signs every delivery: X-Webhook-Signature: sha256=HMAC-SHA256(secret, raw body)"
            className="sm:col-span-2"
          >
            <div className="flex gap-2">
              <Input
                type={showSecret ? 'text' : 'password'}
                autoComplete="new-password"
                value={form.webhook_secret ?? ''}
                onChange={(e) => set('webhook_secret', e.target.value)}
                placeholder="leave empty to send unsigned"
              />
              <Button type="button" variant="ghost" size="icon" onClick={() => setShowSecret((v) => !v)} title={showSecret ? 'Hide' : 'Show'}>
                {showSecret ? <EyeOff /> : <Eye />}
              </Button>
              <Button type="button" variant="outline" className="shrink-0" onClick={() => set('webhook_secret', randomSecret())}>
                <KeyRound /> Generate
              </Button>
            </div>
          </Field>
        </div>

        <div className="grid gap-3 rounded-md border p-4 sm:grid-cols-2">
          {(
            [
              ['auto_generate', 'Auto-generate articles from pending keywords'],
              ['push_indexnow', 'Push to IndexNow (Bing / Yandex)'],
              ['push_google', 'Push to Google Indexing API'],
              ['push_baidu', 'Push to Baidu'],
            ] as const
          ).map(([key, label]) => (
            <div key={key} className="flex items-center justify-between gap-3">
              <Label>{label}</Label>
              <Switch checked={Boolean(form[key])} onCheckedChange={(v) => set(key, v)} />
            </div>
          ))}
          <Field label="Baidu push token" className="sm:col-span-2">
            <Input value={form.baidu_token ?? ''} onChange={(e) => set('baidu_token', e.target.value)} />
          </Field>
          <div className="flex items-center justify-between gap-3 sm:col-span-2">
            <Label>Site enabled</Label>
            <Switch
              checked={form.status === 'active'}
              onCheckedChange={(v) => set('status', v ? 'active' : 'disabled')}
            />
          </div>
        </div>

        <DialogFooter>
          <Button variant="outline" onClick={() => onOpenChange(false)}>
            Cancel
          </Button>
          <Button onClick={() => save.mutate()} disabled={save.isPending || !form.domain}>
            {save.isPending && <Loader2 className="animate-spin" />} Save
          </Button>
        </DialogFooter>
      </DialogContent>
    </Dialog>
  )
}

export default function Sites() {
  const qc = useQueryClient()
  const { data, isLoading } = useQuery({ queryKey: ['sites'], queryFn: () => api.get<{ items: Site[] }>('/sites') })
  const [editing, setEditing] = useState<Site | null>(null)
  const [open, setOpen] = useState(false)
  const profiles = usePromptProfiles()

  const del = useMutation({
    mutationFn: (id: number) => api.del(`/sites/${id}`),
    onSuccess: () => {
      toast.success('Site deleted')
      qc.invalidateQueries({ queryKey: ['sites'] })
    },
    onError: (e) => toast.error(errMsg(e)),
  })

  const sites = data?.items ?? []

  return (
    <div>
      <PageHeader
        title="Sites"
        description="One system, many domains. Each domain gets its own theme, TDK and content."
        actions={
          <Button
            onClick={() => {
              setEditing(null)
              setOpen(true)
            }}
          >
            <Plus /> Add site
          </Button>
        }
      />
      <Card>
        <CardContent className="p-0">
          <Table>
            <TableHeader>
              <TableRow>
                <TableHead>Domain</TableHead>
                <TableHead>Name</TableHead>
                <TableHead>Theme</TableHead>
                <TableHead>Content</TableHead>
                <TableHead>Lang</TableHead>
                <TableHead>Per day</TableHead>
                <TableHead>Push</TableHead>
                <TableHead>Status</TableHead>
                <TableHead className="text-right">Actions</TableHead>
              </TableRow>
            </TableHeader>
            <TableBody>
              {sites.map((s) => (
                <TableRow key={s.id}>
                  <TableCell className="font-medium">
                    <a
                      href={siteURL(s.domain)}
                      target="_blank"
                      rel="noreferrer"
                      className="inline-flex items-center gap-1 hover:underline"
                    >
                      {s.domain} <ExternalLink className="h-3 w-3 text-muted-foreground" />
                    </a>
                  </TableCell>
                  <TableCell>{s.name}</TableCell>
                  <TableCell>
                    <Badge variant="outline">{s.theme_name}</Badge>
                  </TableCell>
                  <TableCell>
                    <div className="flex items-center gap-1">
                      <Badge variant="secondary" title={profiles.find((p) => p.id === s.prompt_profile)?.label}>
                        {s.prompt_profile || 'default'}
                      </Badge>
                      <Badge variant="outline">{s.target_market === 'cn' ? 'CN' : 'Global'}</Badge>
                      {s.cta_url && <Badge variant="info">CTA</Badge>}
                      {(s.meta_pixel_id || s.tiktok_pixel_id) && <Badge variant="info">Pixel</Badge>}
                      {s.auto_social && <Badge variant="info">Social</Badge>}
                      {s.webhook_url && <Badge variant="info">Webhook</Badge>}
                    </div>
                  </TableCell>
                  <TableCell>{s.language}</TableCell>
                  <TableCell>{s.daily_publish_count}</TableCell>
                  <TableCell>
                    <div className="flex gap-1">
                      {s.push_indexnow && <Badge variant="info">IndexNow</Badge>}
                      {s.push_google && <Badge variant="info">Google</Badge>}
                      {s.push_baidu && <Badge variant="info">Baidu</Badge>}
                      {!s.push_indexnow && !s.push_google && !s.push_baidu && <span className="text-muted-foreground">-</span>}
                    </div>
                  </TableCell>
                  <TableCell>
                    <StatusBadge status={s.status} />
                  </TableCell>
                  <TableCell className="text-right">
                    <Button
                      variant="ghost"
                      size="icon"
                      title="Edit"
                      onClick={() => {
                        setEditing(s)
                        setOpen(true)
                      }}
                    >
                      <Pencil />
                    </Button>
                    <Button
                      variant="ghost"
                      size="icon"
                      title="Delete"
                      onClick={() => {
                        if (confirm(`Delete ${s.domain} and ALL its keywords, articles and logs?`)) del.mutate(s.id)
                      }}
                    >
                      <Trash2 className="text-destructive" />
                    </Button>
                  </TableCell>
                </TableRow>
              ))}
              {sites.length === 0 && <EmptyRow cols={9} loading={isLoading} text="No sites yet. Add your first domain." />}
            </TableBody>
          </Table>
        </CardContent>
      </Card>
      <SiteDialog site={editing} open={open} onOpenChange={setOpen} />
    </div>
  )
}
