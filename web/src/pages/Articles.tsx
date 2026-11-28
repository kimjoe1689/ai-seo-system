import { useEffect, useMemo, useState } from 'react'
import { keepPreviousData, useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import {
  Copy,
  Eye,
  EyeOff,
  ExternalLink,
  Loader2,
  MonitorPlay,
  Pencil,
  Plus,
  RefreshCw,
  Search,
  Send,
  Share2,
  Sparkles,
  Trash2,
  X,
} from 'lucide-react'
import { toast } from 'sonner'

import { EmptyRow, Field, PageHeader, Pagination, StatusBadge, errMsg } from '@/components/common'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { Card, CardContent } from '@/components/ui/card'
import { Dialog, DialogContent, DialogDescription, DialogFooter, DialogHeader, DialogTitle } from '@/components/ui/dialog'
import { Input, Textarea } from '@/components/ui/input'
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from '@/components/ui/select'
import { Switch } from '@/components/ui/switch'
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from '@/components/ui/table'
import { Tabs, TabsContent, TabsList, TabsTrigger } from '@/components/ui/tabs'
import { api } from '@/lib/api'
import { useSites } from '@/lib/site-context'
import type { Article, FAQ, Paged, PushLog, Site, SocialPack, VideoScript } from '@/lib/types'
import { formatDateTime, siteURL } from '@/lib/utils'

function useInvalidateArticles() {
  const qc = useQueryClient()
  return () => {
    qc.invalidateQueries({ queryKey: ['articles'] })
    qc.invalidateQueries({ queryKey: ['overview'] })
    qc.invalidateQueries({ queryKey: ['keywords'] })
  }
}

/** Opens a signed, time-limited preview of any article (drafts too), optionally in another theme. */
async function openPreview(id: number, theme?: string) {
  // Open synchronously so the popup is tied to the click, then navigate once the link is signed.
  const win = window.open('about:blank', '_blank')
  try {
    const { url } = await api.get<{ url: string }>(`/articles/${id}/preview-url`, { theme })
    if (win) win.location.href = url
    else window.open(url, '_blank')
  } catch (e) {
    win?.close()
    toast.error(errMsg(e))
  }
}

function PushLogs({ articleId }: { articleId: number }) {
  const { data } = useQuery({
    queryKey: ['push-logs', articleId],
    queryFn: () => api.get<{ items: PushLog[] }>('/push-logs', { article_id: articleId, limit: 10 }),
  })
  if (!data?.items?.length) return null
  return (
    <Field label="Search engine push log">
      <div className="max-h-32 space-y-1 overflow-auto rounded-md border p-2 text-xs">
        {data.items.map((l) => (
          <div key={l.id} className="flex gap-2">
            <span className={l.success ? 'text-emerald-600' : 'text-destructive'}>{l.success ? 'OK ' : 'ERR'}</span>
            <span className="font-medium">{l.engine}</span>
            <span className="text-muted-foreground">{formatDateTime(l.created_at)}</span>
            <span className="truncate text-muted-foreground" title={l.response}>
              {l.response}
            </span>
          </div>
        ))}
      </div>
    </Field>
  )
}

/** Clipboard API needs a secure context; fall back to execCommand for http admin consoles. */
async function copyText(text: string) {
  try {
    if (navigator.clipboard && window.isSecureContext) {
      await navigator.clipboard.writeText(text)
      return true
    }
  } catch {
    // fall back below
  }
  const ta = document.createElement('textarea')
  ta.value = text
  ta.style.position = 'fixed'
  ta.style.opacity = '0'
  document.body.appendChild(ta)
  ta.select()
  const ok = document.execCommand('copy')
  document.body.removeChild(ta)
  return ok
}

interface PlatformView {
  key: string
  label: string
  hint: string
  /** Video scripts keep their section labels when copied as a whole. */
  labelled?: boolean
  sections: { label: string; text: string }[]
  tags?: string[]
}

function scriptSections(s: VideoScript, labels: [string, string, string]) {
  return [
    ...(s.title ? [{ label: 'Title', text: s.title }] : []),
    { label: labels[0], text: s.hook },
    { label: labels[1], text: s.body },
    { label: labels[2], text: s.ending },
  ]
}

function platformViews(p: SocialPack): PlatformView[] {
  const views: (PlatformView | false | undefined)[] =
    p.market === 'cn'
      ? [
          p.xiaohongshu && {
            key: 'xiaohongshu',
            label: '小红书',
            hint: 'Viral note: hook title, emoji paragraphs, 8 topic tags',
            sections: [
              { label: '标题', text: p.xiaohongshu.title },
              { label: '正文', text: p.xiaohongshu.body },
            ],
            tags: p.xiaohongshu.tags,
          },
          p.douyin_script && {
            key: 'douyin',
            label: '抖音 / 视频号',
            hint: '30–45s voice-over script',
            labelled: true,
            sections: scriptSections(p.douyin_script, ['前 3 秒钩子', '中段反转', '结尾悬念']),
            tags: p.douyin_script.hashtags,
          },
          p.zhihu_baijia && {
            key: 'zhihu',
            label: '知乎 / 百家号',
            hint: 'Q&A or objective review version',
            sections: [
              { label: '标题', text: p.zhihu_baijia.title },
              { label: '正文', text: p.zhihu_baijia.body },
            ],
            tags: p.zhihu_baijia.tags,
          },
        ]
      : [
          p.shorts_script && {
            key: 'shorts',
            label: 'TikTok / Shorts',
            hint: '30–45s voice-over script',
            labelled: true,
            sections: scriptSections(p.shorts_script, ['Hook (0–3s)', 'Cliffhanger', 'CTA']),
            tags: p.shorts_script.hashtags,
          },
          p.reddit_post && {
            key: 'reddit',
            label: 'Reddit',
            hint: 'Native fan discussion post',
            sections: [
              ...(p.reddit_post.subreddit ? [{ label: 'Subreddit', text: p.reddit_post.subreddit }] : []),
              { label: 'Title', text: p.reddit_post.title },
              { label: 'Body', text: p.reddit_post.body },
            ],
          },
          p.pinterest_pin && {
            key: 'pinterest',
            label: 'Pinterest',
            hint: 'Pin title, SEO description and keywords',
            sections: [
              { label: 'Title', text: p.pinterest_pin.title },
              { label: 'Description', text: p.pinterest_pin.description },
              ...(p.pinterest_pin.keywords?.length ? [{ label: 'Keywords', text: p.pinterest_pin.keywords.join(', ') }] : []),
            ],
          },
          !!p.x_thread?.length && {
            key: 'x',
            label: 'X / Threads',
            hint: '3-post thread',
            sections: p.x_thread.map((t, i) => ({ label: `Post ${i + 1}`, text: t })),
          },
        ]
  return views.filter((v): v is PlatformView => Boolean(v))
}

function SocialDialog({ article, site, onClose }: { article: Article | null; site?: Site; onClose: () => void }) {
  const qc = useQueryClient()
  const id = article?.id ?? null
  const { data, isLoading } = useQuery({
    queryKey: ['article', id],
    queryFn: () => api.get<Article>(`/articles/${id}`),
    enabled: id !== null,
  })
  const [fillLink, setFillLink] = useState(true)
  const [tab, setTab] = useState('')
  const pack = data?.social ?? null
  const views = useMemo(() => (pack ? platformViews(pack) : []), [pack])
  const liveURL = site && article ? siteURL(site.domain, `/post/${article.slug}`) : ''

  useEffect(() => {
    if (views.length && !views.some((v) => v.key === tab)) setTab(views[0].key)
  }, [views, tab])

  const generate = useMutation({
    mutationFn: () => api.post<{ social: SocialPack }>(`/articles/${id}/generate-social`),
    onSuccess: (res) => {
      qc.setQueryData<Article>(['article', id], (cur) => (cur ? { ...cur, social: res.social } : cur))
      toast.success(article?.status === 'published' && site?.webhook_url ? 'Social pack generated, webhook queued' : 'Social pack generated')
    },
    onError: (e) => toast.error(errMsg(e)),
  })

  const fill = (s: string) => (fillLink && liveURL ? s.split('{link}').join(liveURL) : s)
  const copy = async (text: string, what: string) => {
    if (await copyText(fill(text))) toast.success(`${what} copied`)
    else toast.error('Copy failed - select the text manually')
  }
  const wholeText = (v: PlatformView) =>
    [
      ...v.sections.filter((s) => s.text).map((s) => (v.labelled ? `【${s.label}】\n${s.text}` : s.text)),
      ...(v.tags?.length ? [v.tags.join(' ')] : []),
    ].join('\n\n')

  return (
    <Dialog open={id !== null} onOpenChange={(o) => !o && onClose()}>
      <DialogContent className="max-w-3xl">
        <DialogHeader>
          <DialogTitle>Social distribution</DialogTitle>
          <DialogDescription className="truncate">{article?.title}</DialogDescription>
        </DialogHeader>

        {isLoading ? (
          <div className="flex h-40 items-center justify-center text-muted-foreground">
            <Loader2 className="animate-spin" />
          </div>
        ) : !pack ? (
          <div className="flex flex-col items-center gap-3 py-10 text-center text-sm text-muted-foreground">
            <p>
              No social pack yet. One LLM call derives{' '}
              {site?.target_market === 'cn'
                ? 'a Xiaohongshu note, a Douyin / Channels script and a Zhihu / Baijiahao post'
                : 'a TikTok / Shorts script, a Reddit post, a Pinterest pin and an X thread'}
              .
            </p>
            <Button onClick={() => generate.mutate()} disabled={generate.isPending}>
              {generate.isPending ? <Loader2 className="animate-spin" /> : <Sparkles />} Generate
            </Button>
          </div>
        ) : (
          <div className="space-y-3">
            <div className="flex flex-wrap items-center justify-between gap-2 text-xs text-muted-foreground">
              <span>
                {pack.market === 'cn' ? 'CN pack' : 'Global pack'} · generated {formatDateTime(pack.generated_at)}
              </span>
              <label className="flex items-center gap-2">
                <Switch checked={fillLink} onCheckedChange={setFillLink} disabled={!liveURL} />
                Replace <code className="rounded bg-muted px-1">{'{link}'}</code> with the article URL when copying
              </label>
            </div>
            <Tabs value={tab} onValueChange={setTab}>
              <TabsList className="h-auto flex-wrap justify-start">
                {views.map((v) => (
                  <TabsTrigger key={v.key} value={v.key}>
                    {v.label}
                  </TabsTrigger>
                ))}
              </TabsList>
              {views.map((v) => (
                <TabsContent key={v.key} value={v.key} className="space-y-3">
                  <div className="flex items-center justify-between gap-2">
                    <p className="text-xs text-muted-foreground">{v.hint}</p>
                    <Button size="sm" onClick={() => copy(wholeText(v), v.label)}>
                      <Copy /> Copy all
                    </Button>
                  </div>
                  {v.sections
                    .filter((s) => s.text)
                    .map((s) => (
                      <div key={s.label} className="rounded-md border">
                        <div className="flex items-center justify-between border-b bg-muted/40 px-3 py-1.5">
                          <span className="text-xs font-medium">{s.label}</span>
                          <Button variant="ghost" size="sm" className="h-7" onClick={() => copy(s.text, s.label)}>
                            <Copy /> Copy
                          </Button>
                        </div>
                        <p className="max-h-64 overflow-auto whitespace-pre-wrap px-3 py-2 text-sm">{fill(s.text)}</p>
                      </div>
                    ))}
                  {!!v.tags?.length && (
                    <div className="flex flex-wrap items-center gap-1.5">
                      {v.tags.map((t) => (
                        <Badge key={t} variant="secondary">
                          {t}
                        </Badge>
                      ))}
                      <Button variant="ghost" size="sm" className="h-7" onClick={() => copy(v.tags!.join(' '), 'Tags')}>
                        <Copy /> Copy tags
                      </Button>
                    </div>
                  )}
                </TabsContent>
              ))}
            </Tabs>
          </div>
        )}

        <DialogFooter>
          <Button variant="outline" onClick={onClose}>
            Close
          </Button>
          {pack && (
            <Button variant="outline" onClick={() => generate.mutate()} disabled={generate.isPending}>
              {generate.isPending ? <Loader2 className="animate-spin" /> : <RefreshCw />} Regenerate
            </Button>
          )}
        </DialogFooter>
      </DialogContent>
    </Dialog>
  )
}

function EditDialog({ id, onClose }: { id: number | null; onClose: () => void }) {
  const invalidate = useInvalidateArticles()
  const { data, isLoading } = useQuery({
    queryKey: ['article', id],
    queryFn: () => api.get<Article>(`/articles/${id}`),
    enabled: id !== null,
  })
  const [f, setF] = useState<Article | null>(null)
  const [previewTheme, setPreviewTheme] = useState('site')
  const themes = useQuery({ queryKey: ['themes'], queryFn: () => api.get<{ items: string[] }>('/themes') })

  useEffect(() => {
    if (data) setF({ ...data, faq_json: data.faq_json ?? [] })
  }, [data])

  const save = useMutation({
    mutationFn: () =>
      api.put<Article>(`/articles/${id}`, {
        title: f?.title,
        slug: f?.slug,
        meta_description: f?.meta_description,
        content_markdown: f?.content_markdown,
        cover_image_url: f?.cover_image_url,
        faq_json: f?.faq_json,
        category: f?.category,
        tags: f?.tags,
      }),
    onSuccess: () => {
      toast.success('Article saved')
      invalidate()
      onClose()
    },
    onError: (e) => toast.error(errMsg(e)),
  })

  const setFaq = (i: number, patch: Partial<FAQ>) =>
    setF((cur) => (cur ? { ...cur, faq_json: cur.faq_json.map((q, j) => (j === i ? { ...q, ...patch } : q)) } : cur))

  return (
    <Dialog open={id !== null} onOpenChange={(o) => !o && onClose()}>
      <DialogContent className="max-w-4xl">
        <DialogHeader>
          <DialogTitle>Edit article</DialogTitle>
          <DialogDescription>Markdown is converted to HTML when you save. Raw HTML is not allowed.</DialogDescription>
        </DialogHeader>
        {isLoading || !f ? (
          <div className="flex h-40 items-center justify-center text-muted-foreground">
            <Loader2 className="animate-spin" />
          </div>
        ) : (
          <div className="grid gap-4">
            <Field label="Title (H1)">
              <Input value={f.title} onChange={(e) => setF({ ...f, title: e.target.value })} />
            </Field>
            <div className="grid gap-4 sm:grid-cols-3">
              <Field label="Slug">
                <Input value={f.slug} onChange={(e) => setF({ ...f, slug: e.target.value })} />
              </Field>
              <Field label="Category">
                <Input value={f.category} onChange={(e) => setF({ ...f, category: e.target.value })} />
              </Field>
              <Field label="Tags" hint="comma separated">
                <Input value={f.tags} onChange={(e) => setF({ ...f, tags: e.target.value })} />
              </Field>
            </div>
            <Field label={`Meta description (${f.meta_description.length} chars)`}>
              <Textarea rows={2} value={f.meta_description} onChange={(e) => setF({ ...f, meta_description: e.target.value })} />
            </Field>
            <Field label="Cover image URL">
              <Input value={f.cover_image_url} onChange={(e) => setF({ ...f, cover_image_url: e.target.value })} />
            </Field>
            <Field label="Content (Markdown)">
              <Textarea
                rows={16}
                className="font-mono text-xs"
                value={f.content_markdown ?? ''}
                onChange={(e) => setF({ ...f, content_markdown: e.target.value })}
              />
            </Field>

            <div className="space-y-2">
              <div className="flex items-center justify-between">
                <span className="text-sm font-medium">FAQ (rendered + FAQPage JSON-LD)</span>
                <Button
                  type="button"
                  variant="outline"
                  size="sm"
                  onClick={() => setF({ ...f, faq_json: [...f.faq_json, { question: '', answer: '' }] })}
                >
                  <Plus /> Add Q&amp;A
                </Button>
              </div>
              {f.faq_json.map((q, i) => (
                <div key={i} className="grid gap-2 rounded-md border p-3">
                  <div className="flex gap-2">
                    <Input placeholder="Question" value={q.question} onChange={(e) => setFaq(i, { question: e.target.value })} />
                    <Button
                      type="button"
                      variant="ghost"
                      size="icon"
                      onClick={() => setF({ ...f, faq_json: f.faq_json.filter((_, j) => j !== i) })}
                    >
                      <X />
                    </Button>
                  </div>
                  <Textarea rows={2} placeholder="Answer" value={q.answer} onChange={(e) => setFaq(i, { answer: e.target.value })} />
                </div>
              ))}
            </div>
            {f.drama && (
              <Field label={`Structured drama facts (${f.drama.kind}, emitted as JSON-LD)`}>
                <p className="rounded-md border p-2 text-xs text-muted-foreground">
                  {f.drama.kind === 'list'
                    ? (f.drama.items ?? []).map((it, i) => `${i + 1}. ${it.title}`).join('  ')
                    : [f.drama.title, f.drama.genres?.join(' / '), f.drama.episodes ? `${f.drama.episodes} eps` : '', f.drama.platforms?.join(', ')]
                        .filter(Boolean)
                        .join(' · ')}
                </p>
              </Field>
            )}
            {f.status === 'published' && <PushLogs articleId={f.id} />}
          </div>
        )}
        <DialogFooter className="sm:justify-between">
          <div className="flex items-center gap-2">
            <Select value={previewTheme} onValueChange={setPreviewTheme}>
              <SelectTrigger className="w-[180px]">
                <SelectValue />
              </SelectTrigger>
              <SelectContent>
                <SelectItem value="site">Site theme</SelectItem>
                {(themes.data?.items ?? []).map((t) => (
                  <SelectItem key={t} value={t}>
                    {t}
                  </SelectItem>
                ))}
              </SelectContent>
            </Select>
            <Button
              variant="outline"
              disabled={id === null}
              title="Preview the saved version"
              onClick={() => id !== null && openPreview(id, previewTheme === 'site' ? undefined : previewTheme)}
            >
              <MonitorPlay /> Preview
            </Button>
          </div>
          <div className="flex gap-2">
            <Button variant="outline" onClick={onClose}>
              Cancel
            </Button>
            <Button onClick={() => save.mutate()} disabled={save.isPending || !f}>
              {save.isPending && <Loader2 className="animate-spin" />} Save
            </Button>
          </div>
        </DialogFooter>
      </DialogContent>
    </Dialog>
  )
}

export default function Articles() {
  const { siteId, sites } = useSites()
  const invalidate = useInvalidateArticles()
  const [page, setPage] = useState(1)
  const [status, setStatus] = useState('all')
  const [q, setQ] = useState('')
  const [search, setSearch] = useState('')
  const [editId, setEditId] = useState<number | null>(null)
  const [socialFor, setSocialFor] = useState<Article | null>(null)

  useEffect(() => setPage(1), [siteId, status, search])

  const { data, isLoading } = useQuery({
    queryKey: ['articles', siteId, status, search, page],
    queryFn: () =>
      api.get<Paged<Article>>('/articles', { site_id: siteId, status: status === 'all' ? '' : status, q: search, page, page_size: 20 }),
    placeholderData: keepPreviousData,
    refetchInterval: 10_000,
  })
  const items = data?.items ?? []
  const siteOf = (id: number) => sites.find((s) => s.id === id)

  const act = (fn: (a: Article) => Promise<unknown>, okMsg: string) => ({
    mutationFn: fn,
    onSuccess: () => {
      toast.success(okMsg)
      invalidate()
    },
    onError: (e: unknown) => toast.error(errMsg(e)),
  })
  const publish = useMutation(act((a) => api.post(`/articles/${a.id}/publish`), 'Published. URL push queued.'))
  const unpublish = useMutation(act((a) => api.post(`/articles/${a.id}/unpublish`), 'Moved back to draft'))
  const push = useMutation(act((a) => api.post(`/articles/${a.id}/push`), 'Search engine push queued'))
  const remove = useMutation(act((a) => api.del(`/articles/${a.id}`), 'Article deleted (keyword reset to pending)'))

  return (
    <div>
      <PageHeader title="Articles" description="AI generated drafts waiting for their publish slot, and everything already live." />
      <Card>
        <CardContent className="p-4">
          <div className="mb-4 flex flex-wrap items-center gap-3">
            <Select value={status} onValueChange={setStatus}>
              <SelectTrigger className="w-[150px]">
                <SelectValue />
              </SelectTrigger>
              <SelectContent>
                <SelectItem value="all">All statuses</SelectItem>
                <SelectItem value="draft">Draft</SelectItem>
                <SelectItem value="published">Published</SelectItem>
              </SelectContent>
            </Select>
            <form
              className="flex items-center gap-2"
              onSubmit={(e) => {
                e.preventDefault()
                setSearch(q.trim())
              }}
            >
              <Input className="w-64" placeholder="Search titles…" value={q} onChange={(e) => setQ(e.target.value)} />
              <Button type="submit" variant="outline" size="icon" title="Search">
                <Search />
              </Button>
            </form>
          </div>

          <Table>
            <TableHeader>
              <TableRow>
                <TableHead>Title</TableHead>
                {!siteId && <TableHead>Site</TableHead>}
                <TableHead>Category</TableHead>
                <TableHead>Status</TableHead>
                <TableHead>Published</TableHead>
                <TableHead className="text-right">Actions</TableHead>
              </TableRow>
            </TableHeader>
            <TableBody>
              {items.map((a) => {
                const site = siteOf(a.site_id)
                return (
                  <TableRow key={a.id}>
                    <TableCell className="max-w-[360px]">
                      <p className="truncate font-medium" title={a.title}>
                        {a.title}
                      </p>
                      <p className="truncate font-mono text-xs text-muted-foreground">/post/{a.slug}</p>
                    </TableCell>
                    {!siteId && <TableCell className="text-muted-foreground">{site?.domain ?? `#${a.site_id}`}</TableCell>}
                    <TableCell className="text-muted-foreground">{a.category || '-'}</TableCell>
                    <TableCell>
                      <StatusBadge status={a.status} />
                    </TableCell>
                    <TableCell className="whitespace-nowrap text-muted-foreground">{formatDateTime(a.published_at)}</TableCell>
                    <TableCell className="whitespace-nowrap text-right">
                      <Button variant="ghost" size="icon" title="Edit" onClick={() => setEditId(a.id)}>
                        <Pencil />
                      </Button>
                      <Button variant="ghost" size="icon" title="Front-end preview (site theme)" onClick={() => openPreview(a.id)}>
                        <MonitorPlay />
                      </Button>
                      <Button variant="ghost" size="icon" title="Social distribution pack" onClick={() => setSocialFor(a)}>
                        <Share2 />
                      </Button>
                      {a.status === 'draft' ? (
                        <Button variant="ghost" size="icon" title="Publish now" onClick={() => publish.mutate(a)}>
                          <Eye />
                        </Button>
                      ) : (
                        <>
                          {site && (
                            <Button variant="ghost" size="icon" title="Open live page" asChild>
                              <a href={siteURL(site.domain, `/post/${a.slug}`)} target="_blank" rel="noreferrer">
                                <ExternalLink />
                              </a>
                            </Button>
                          )}
                          <Button variant="ghost" size="icon" title="Re-push to search engines" onClick={() => push.mutate(a)}>
                            <Send />
                          </Button>
                          <Button variant="ghost" size="icon" title="Unpublish" onClick={() => unpublish.mutate(a)}>
                            <EyeOff />
                          </Button>
                        </>
                      )}
                      <Button
                        variant="ghost"
                        size="icon"
                        title="Delete"
                        onClick={() => confirm(`Delete "${a.title}"?`) && remove.mutate(a)}
                      >
                        <Trash2 className="text-destructive" />
                      </Button>
                    </TableCell>
                  </TableRow>
                )
              })}
              {items.length === 0 && <EmptyRow cols={siteId ? 5 : 6} loading={isLoading} text="No articles yet. Generate some from the Keywords page." />}
            </TableBody>
          </Table>
          <Pagination page={page} pageSize={20} total={data?.total ?? 0} onChange={setPage} />
        </CardContent>
      </Card>
      <EditDialog id={editId} onClose={() => setEditId(null)} />
      <SocialDialog article={socialFor} site={socialFor ? siteOf(socialFor.site_id) : undefined} onClose={() => setSocialFor(null)} />
    </div>
  )
}
