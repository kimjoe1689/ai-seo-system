import { useEffect, useRef, useState } from 'react'
import { keepPreviousData, useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { Film, Loader2, Plus, RotateCcw, Search, Sparkles, Trash2, Upload, Wand2 } from 'lucide-react'
import { toast } from 'sonner'

import { EmptyRow, Field, PageHeader, Pagination, StatusBadge, errMsg } from '@/components/common'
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
import { useSites } from '@/lib/site-context'
import type { Intent, Keyword, KeywordStatus, Paged } from '@/lib/types'

type KeywordPage = Paged<Keyword> & { status_counts: Partial<Record<KeywordStatus, number>> }

const STATUSES: KeywordStatus[] = ['pending', 'generating', 'drafted', 'published', 'failed']

function useInvalidateKeywords() {
  const qc = useQueryClient()
  return () => {
    qc.invalidateQueries({ queryKey: ['keywords'] })
    qc.invalidateQueries({ queryKey: ['overview'] })
  }
}

function IntentSelect({ value, onChange, allowMixed }: { value: string; onChange: (v: string) => void; allowMixed?: boolean }) {
  return (
    <Select value={value} onValueChange={onChange}>
      <SelectTrigger>
        <SelectValue />
      </SelectTrigger>
      <SelectContent>
        {allowMixed && <SelectItem value="mixed">Mixed</SelectItem>}
        <SelectItem value="informational">Informational</SelectItem>
        <SelectItem value="commercial">Commercial</SelectItem>
      </SelectContent>
    </Select>
  )
}

/** Site picker used inside dialogs when the global scope is "All sites". */
function useDialogSite() {
  const { sites, siteId } = useSites()
  const [id, setId] = useState(siteId || sites[0]?.id || 0)
  useEffect(() => {
    setId(siteId || sites[0]?.id || 0)
  }, [siteId, sites])
  const picker = (
    <Field label="Site">
      <Select value={String(id)} onValueChange={(v) => setId(Number(v))}>
        <SelectTrigger>
          <SelectValue placeholder="Select a site" />
        </SelectTrigger>
        <SelectContent>
          {sites.map((s) => (
            <SelectItem key={s.id} value={String(s.id)}>
              {s.domain}
            </SelectItem>
          ))}
        </SelectContent>
      </Select>
    </Field>
  )
  return { id, site: sites.find((s) => s.id === id), picker }
}

function DramaExpandDialog({ open, onOpenChange }: { open: boolean; onOpenChange: (o: boolean) => void }) {
  const invalidate = useInvalidateKeywords()
  const { id: siteId, site, picker } = useDialogSite()
  const [text, setText] = useState('')
  const [cluster, setCluster] = useState('')
  const [priority, setPriority] = useState(0)

  const market = site?.target_market === 'cn' || (!site?.target_market && site?.language?.toLowerCase().startsWith('zh')) ? 'cn' : 'global'
  const formulas =
    market === 'cn'
      ? ['《剧名》大结局是什么', '《剧名》剧情介绍', '《剧名》演员表男女主是谁', '《剧名》全集分集剧情']
      : [
          'where to watch [Drama] full episodes',
          '[Drama] ending explained',
          '[Drama] cast and characters',
          '[Drama] review and plot',
        ]

  const run = useMutation({
    mutationFn: () =>
      api.post<{ market: string; titles: number; generated: number; inserted: number; skipped: number }>('/keywords/expand-drama', {
        site_id: siteId,
        text,
        cluster_group: cluster,
        priority,
      }),
    onSuccess: (r) => {
      toast.success(`已为 ${r.titles} 部短剧生成 ${r.generated} 个词：新增 ${r.inserted} 个，去重跳过 ${r.skipped} 个`)
      invalidate()
      setText('')
      onOpenChange(false)
    },
    onError: (e) => toast.error(errMsg(e)),
  })

  return (
    <Dialog open={open} onOpenChange={onOpenChange}>
      <DialogContent>
        <DialogHeader>
          <DialogTitle>短剧剧名一键拓词</DialogTitle>
          <DialogDescription>每行输入 1 个短剧剧名，按当前站点市场自动套用高意图长尾词公式并去重入库。</DialogDescription>
        </DialogHeader>
        {picker}
        <div className="rounded-md border bg-muted/40 p-3 text-xs">
          <div className="mb-1.5 flex items-center gap-2 font-medium">
            <span>当前市场预设公式</span>
            <Badge variant="outline">{market === 'cn' ? 'CN 中文市场' : 'Global 海外市场'}</Badge>
          </div>
          <ul className="list-disc space-y-0.5 pl-4 text-muted-foreground">
            {formulas.map((f) => (
              <li key={f}>{f}</li>
            ))}
          </ul>
        </div>
        <Field label="短剧剧名（每行一个）">
          <Textarea
            rows={6}
            value={text}
            onChange={(e) => setText(e.target.value)}
            placeholder={market === 'cn' ? '契约新娘\n闪婚总裁\n重生之千金归来' : 'Contract Bride\nThe Double Life\nHidden Billionaire'}
          />
        </Field>
        <div className="grid gap-4 sm:grid-cols-2">
          <Field label="Cluster / 分类（可选）" hint="留空时默认使用每部剧名">
            <Input value={cluster} onChange={(e) => setCluster(e.target.value)} placeholder="留空则按剧名分组" />
          </Field>
          <Field label="优先级" hint="数值越大越优先生成">
            <Input type="number" value={priority} onChange={(e) => setPriority(Number(e.target.value))} />
          </Field>
        </div>
        <DialogFooter>
          <Button variant="outline" onClick={() => onOpenChange(false)}>
            Cancel
          </Button>
          <Button onClick={() => run.mutate()} disabled={run.isPending || !siteId || !text.trim()}>
            {run.isPending ? <Loader2 className="animate-spin" /> : <Film />} 一键拓词并入库
          </Button>
        </DialogFooter>
      </DialogContent>
    </Dialog>
  )
}

function ImportDialog({ open, onOpenChange }: { open: boolean; onOpenChange: (o: boolean) => void }) {
  const invalidate = useInvalidateKeywords()
  const { id: siteId, picker } = useDialogSite()
  const [text, setText] = useState('')
  const [intent, setIntent] = useState<string>('informational')
  const [cluster, setCluster] = useState('')
  const fileRef = useRef<HTMLInputElement>(null)
  const [fileName, setFileName] = useState('')

  const run = useMutation({
    mutationFn: async () => {
      const file = fileRef.current?.files?.[0]
      if (file) {
        const fd = new FormData()
        fd.set('site_id', String(siteId))
        fd.set('intent', intent)
        fd.set('cluster_group', cluster)
        fd.set('file', file)
        return api.upload<{ inserted: number; skipped: number }>('/keywords/import', fd)
      }
      return api.post<{ inserted: number; skipped: number }>('/keywords/import', {
        site_id: siteId,
        text,
        intent,
        cluster_group: cluster,
      })
    },
    onSuccess: (r) => {
      toast.success(`Imported ${r.inserted} keywords (${r.skipped} duplicates skipped)`)
      invalidate()
      setText('')
      setFileName('')
      if (fileRef.current) fileRef.current.value = ''
      onOpenChange(false)
    },
    onError: (e) => toast.error(errMsg(e)),
  })

  return (
    <Dialog open={open} onOpenChange={onOpenChange}>
      <DialogContent>
        <DialogHeader>
          <DialogTitle>Import keywords</DialogTitle>
          <DialogDescription>
            One keyword per line, or a CSV with columns <code>keyword,intent,cluster_group,priority</code>.
          </DialogDescription>
        </DialogHeader>
        {picker}
        <Field label="Paste keywords">
          <Textarea rows={8} value={text} onChange={(e) => setText(e.target.value)} placeholder={'best crm software\nhow to choose a crm'} />
        </Field>
        <Field label="…or upload a CSV / TXT file">
          <div className="flex items-center gap-2">
            <input
              ref={fileRef}
              type="file"
              accept=".csv,.txt,text/csv,text/plain"
              className="hidden"
              onChange={(e) => setFileName(e.target.files?.[0]?.name ?? '')}
            />
            <Button type="button" variant="outline" size="sm" onClick={() => fileRef.current?.click()}>
              <Upload /> Choose file
            </Button>
            <span className="text-sm text-muted-foreground">{fileName || 'No file selected'}</span>
          </div>
        </Field>
        <div className="grid gap-4 sm:grid-cols-2">
          <Field label="Default intent">
            <IntentSelect value={intent} onChange={setIntent} />
          </Field>
          <Field label="Default cluster / category">
            <Input value={cluster} onChange={(e) => setCluster(e.target.value)} placeholder="e.g. CRM" />
          </Field>
        </div>
        <DialogFooter>
          <Button onClick={() => run.mutate()} disabled={run.isPending || !siteId || (!text.trim() && !fileName)}>
            {run.isPending && <Loader2 className="animate-spin" />} Import
          </Button>
        </DialogFooter>
      </DialogContent>
    </Dialog>
  )
}

function ExpandDialog({ open, onOpenChange }: { open: boolean; onOpenChange: (o: boolean) => void }) {
  const invalidate = useInvalidateKeywords()
  const { id: siteId, picker } = useDialogSite()
  const [seed, setSeed] = useState('')
  const [count, setCount] = useState(30)
  const [intent, setIntent] = useState('mixed')
  const [cluster, setCluster] = useState('')

  const run = useMutation({
    mutationFn: () =>
      api.post<{ generated: number; inserted: number }>('/keywords/expand', {
        site_id: siteId,
        seed,
        count,
        intent: intent === 'mixed' ? '' : intent,
        cluster_group: cluster,
      }),
    onSuccess: (r) => {
      toast.success(`AI generated ${r.generated} long-tail keywords, ${r.inserted} new`)
      invalidate()
      onOpenChange(false)
    },
    onError: (e) => toast.error(errMsg(e)),
  })

  return (
    <Dialog open={open} onOpenChange={onOpenChange}>
      <DialogContent>
        <DialogHeader>
          <DialogTitle>Expand with AI</DialogTitle>
          <DialogDescription>Give the model a core keyword and it will fission it into long-tail queries.</DialogDescription>
        </DialogHeader>
        {picker}
        <Field label="Seed keyword">
          <Input value={seed} onChange={(e) => setSeed(e.target.value)} placeholder="e.g. standing desk" />
        </Field>
        <div className="grid gap-4 sm:grid-cols-2">
          <Field label="How many">
            <Input type="number" min={5} max={100} value={count} onChange={(e) => setCount(Number(e.target.value))} />
          </Field>
          <Field label="Intent">
            <IntentSelect value={intent} onChange={setIntent} allowMixed />
          </Field>
        </div>
        <Field label="Cluster / category override" hint="Leave empty to let the AI group them into clusters">
          <Input value={cluster} onChange={(e) => setCluster(e.target.value)} />
        </Field>
        <DialogFooter>
          <Button onClick={() => run.mutate()} disabled={run.isPending || !siteId || !seed.trim()}>
            {run.isPending ? <Loader2 className="animate-spin" /> : <Wand2 />} Generate keywords
          </Button>
        </DialogFooter>
      </DialogContent>
    </Dialog>
  )
}

function AddDialog({ open, onOpenChange }: { open: boolean; onOpenChange: (o: boolean) => void }) {
  const invalidate = useInvalidateKeywords()
  const { id: siteId, picker } = useDialogSite()
  const [keyword, setKeyword] = useState('')
  const [intent, setIntent] = useState('informational')
  const [cluster, setCluster] = useState('')
  const [priority, setPriority] = useState(0)

  const run = useMutation({
    mutationFn: () =>
      api.post('/keywords', { site_id: siteId, keyword, intent, cluster_group: cluster, priority }),
    onSuccess: () => {
      toast.success('Keyword added')
      invalidate()
      setKeyword('')
      onOpenChange(false)
    },
    onError: (e) => toast.error(errMsg(e)),
  })

  return (
    <Dialog open={open} onOpenChange={onOpenChange}>
      <DialogContent>
        <DialogHeader>
          <DialogTitle>Add keyword</DialogTitle>
        </DialogHeader>
        {picker}
        <Field label="Keyword">
          <Input value={keyword} onChange={(e) => setKeyword(e.target.value)} />
        </Field>
        <div className="grid gap-4 sm:grid-cols-3">
          <Field label="Intent">
            <IntentSelect value={intent} onChange={setIntent} />
          </Field>
          <Field label="Cluster">
            <Input value={cluster} onChange={(e) => setCluster(e.target.value)} />
          </Field>
          <Field label="Priority" hint="Higher first">
            <Input type="number" value={priority} onChange={(e) => setPriority(Number(e.target.value))} />
          </Field>
        </div>
        <DialogFooter>
          <Button onClick={() => run.mutate()} disabled={run.isPending || !siteId || !keyword.trim()}>
            {run.isPending && <Loader2 className="animate-spin" />} Add
          </Button>
        </DialogFooter>
      </DialogContent>
    </Dialog>
  )
}

export default function Keywords() {
  const { siteId, sites } = useSites()
  const invalidate = useInvalidateKeywords()
  const [page, setPage] = useState(1)
  const [status, setStatus] = useState('all')
  const [q, setQ] = useState('')
  const [search, setSearch] = useState('')
  const [selected, setSelected] = useState<Set<number>>(new Set())
  const [autoPublish, setAutoPublish] = useState(false)
  const [dialog, setDialog] = useState<'import' | 'expand' | 'drama' | 'add' | null>(null)

  useEffect(() => {
    setPage(1)
    setSelected(new Set())
  }, [siteId, status, search])

  const { data, isLoading } = useQuery({
    queryKey: ['keywords', siteId, status, search, page],
    queryFn: () =>
      api.get<KeywordPage>('/keywords', {
        site_id: siteId,
        status: status === 'all' ? '' : status,
        q: search,
        page,
        page_size: 20,
      }),
    placeholderData: keepPreviousData,
    // generation happens in the background: keep the status column fresh
    refetchInterval: 8000,
  })

  const items = data?.items ?? []
  const domainOf = (id: number) => sites.find((s) => s.id === id)?.domain ?? `#${id}`

  const generate = useMutation({
    mutationFn: (body: { ids?: number[]; site_id?: number; count?: number }) =>
      api.post<{ queued: number; requested: number }>('/keywords/generate', { ...body, auto_publish: autoPublish }),
    onSuccess: (r) => {
      toast.success(r.queued ? `Queued ${r.queued} keyword(s) for AI generation` : 'Nothing was queued (already generating or published?)')
      setSelected(new Set())
      invalidate()
    },
    onError: (e) => toast.error(errMsg(e)),
  })

  const remove = useMutation({
    mutationFn: (ids: number[]) => api.post<{ deleted: number }>('/keywords/batch-delete', { ids }),
    onSuccess: (r) => {
      toast.success(`Deleted ${r.deleted} keyword(s)`)
      setSelected(new Set())
      invalidate()
    },
    onError: (e) => toast.error(errMsg(e)),
  })

  const reset = useMutation({
    mutationFn: (id: number) => api.put(`/keywords/${id}`, { status: 'pending' }),
    onSuccess: invalidate,
    onError: (e) => toast.error(errMsg(e)),
  })

  const allSelected = items.length > 0 && items.every((k) => selected.has(k.id))
  const toggleAll = () => setSelected(allSelected ? new Set() : new Set(items.map((k) => k.id)))
  const toggle = (id: number) =>
    setSelected((s) => {
      const n = new Set(s)
      if (n.has(id)) n.delete(id)
      else n.add(id)
      return n
    })

  return (
    <div>
      <PageHeader
        title="Keywords"
        description="Keyword library: import, expand with AI, and feed the content pipeline."
        actions={
          <>
            <Button variant="outline" onClick={() => setDialog('add')}>
              <Plus /> Add
            </Button>
            <Button variant="outline" onClick={() => setDialog('import')}>
              <Upload /> Import
            </Button>
            <Button variant="outline" onClick={() => setDialog('drama')}>
              <Film /> 短剧剧名一键拓词
            </Button>
            <Button onClick={() => setDialog('expand')}>
              <Wand2 /> Expand with AI
            </Button>
          </>
        }
      />

      <div className="mb-4 flex flex-wrap gap-2">
        {STATUSES.map((s) => (
          <button
            key={s}
            onClick={() => setStatus(status === s ? 'all' : s)}
            className={`rounded-full border px-3 py-1 text-xs transition-colors ${status === s ? 'border-primary bg-primary text-primary-foreground' : 'bg-background hover:bg-accent'}`}
          >
            {s} · {data?.status_counts?.[s] ?? 0}
          </button>
        ))}
      </div>

      <Card>
        <CardContent className="p-4">
          <div className="mb-4 flex flex-wrap items-center gap-3">
            <form
              className="flex items-center gap-2"
              onSubmit={(e) => {
                e.preventDefault()
                setSearch(q.trim())
              }}
            >
              <Input className="w-64" placeholder="Search keywords…" value={q} onChange={(e) => setQ(e.target.value)} />
              <Button type="submit" variant="outline" size="icon" title="Search">
                <Search />
              </Button>
            </form>

            <div className="ml-auto flex flex-wrap items-center gap-3">
              <div className="flex items-center gap-2">
                <Switch checked={autoPublish} onCheckedChange={setAutoPublish} id="auto-publish" />
                <Label htmlFor="auto-publish" className="text-xs">
                  Publish immediately
                </Label>
              </div>
              <Button
                size="sm"
                disabled={selected.size === 0 || generate.isPending}
                onClick={() => generate.mutate({ ids: [...selected] })}
              >
                {generate.isPending ? <Loader2 className="animate-spin" /> : <Sparkles />} Generate selected ({selected.size})
              </Button>
              <Button
                size="sm"
                variant="outline"
                disabled={!siteId || generate.isPending}
                title={siteId ? 'Queue the 5 highest priority pending keywords' : 'Select a site first'}
                onClick={() => generate.mutate({ site_id: siteId, count: 5 })}
              >
                Generate top 5
              </Button>
              <Button
                size="sm"
                variant="outline"
                disabled={selected.size === 0 || remove.isPending}
                onClick={() => confirm(`Delete ${selected.size} keyword(s)?`) && remove.mutate([...selected])}
              >
                <Trash2 /> Delete
              </Button>
            </div>
          </div>

          <Table>
            <TableHeader>
              <TableRow>
                <TableHead className="w-10">
                  <input type="checkbox" checked={allSelected} onChange={toggleAll} aria-label="Select all" />
                </TableHead>
                <TableHead>Keyword</TableHead>
                {!siteId && <TableHead>Site</TableHead>}
                <TableHead>Intent</TableHead>
                <TableHead>Cluster</TableHead>
                <TableHead>Priority</TableHead>
                <TableHead>Status</TableHead>
                <TableHead className="w-12" />
              </TableRow>
            </TableHeader>
            <TableBody>
              {items.map((k) => (
                <TableRow key={k.id} data-state={selected.has(k.id) ? 'selected' : undefined}>
                  <TableCell>
                    <input type="checkbox" checked={selected.has(k.id)} onChange={() => toggle(k.id)} aria-label={`Select ${k.keyword}`} />
                  </TableCell>
                  <TableCell className="font-medium">{k.keyword}</TableCell>
                  {!siteId && <TableCell className="text-muted-foreground">{domainOf(k.site_id)}</TableCell>}
                  <TableCell>
                    <Badge variant={k.intent === 'commercial' ? 'warning' : 'secondary'}>{(k.intent as Intent).slice(0, 4)}.</Badge>
                  </TableCell>
                  <TableCell className="text-muted-foreground">{k.cluster_group || '-'}</TableCell>
                  <TableCell>{k.priority}</TableCell>
                  <TableCell>
                    <StatusBadge status={k.status} title={k.error_msg} />
                    {k.status === 'failed' && k.error_msg && (
                      <p className="mt-1 max-w-[260px] truncate text-xs text-destructive" title={k.error_msg}>
                        {k.error_msg}
                      </p>
                    )}
                  </TableCell>
                  <TableCell>
                    {k.status === 'failed' && (
                      <Button variant="ghost" size="icon" title="Reset to pending" onClick={() => reset.mutate(k.id)}>
                        <RotateCcw />
                      </Button>
                    )}
                  </TableCell>
                </TableRow>
              ))}
              {items.length === 0 && <EmptyRow cols={siteId ? 7 : 8} loading={isLoading} text="No keywords. Import some or expand a seed keyword with AI." />}
            </TableBody>
          </Table>
          <Pagination page={page} pageSize={20} total={data?.total ?? 0} onChange={setPage} />
        </CardContent>
      </Card>

      <AddDialog open={dialog === 'add'} onOpenChange={(o) => !o && setDialog(null)} />
      <ImportDialog open={dialog === 'import'} onOpenChange={(o) => !o && setDialog(null)} />
      <DramaExpandDialog open={dialog === 'drama'} onOpenChange={(o) => !o && setDialog(null)} />
      <ExpandDialog open={dialog === 'expand'} onOpenChange={(o) => !o && setDialog(null)} />
    </div>
  )
}
