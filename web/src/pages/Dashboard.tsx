import { useState } from 'react'
import { useMutation, useQuery } from '@tanstack/react-query'
import { Bot, CalendarCheck, FileClock, FileText, Globe, Image as ImageIcon, KeyRound, Play, Search, Sparkles, Target, Upload, Users } from 'lucide-react'
import { toast } from 'sonner'
import { Area, AreaChart, Bar, BarChart, CartesianGrid, Legend, ResponsiveContainer, Tooltip, XAxis, YAxis } from 'recharts'

import { EmptyRow, PageHeader, errMsg } from '@/components/common'
import { Button } from '@/components/ui/button'
import { Card, CardContent, CardDescription, CardHeader, CardTitle } from '@/components/ui/card'
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from '@/components/ui/select'
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from '@/components/ui/table'
import { api } from '@/lib/api'
import { useSites } from '@/lib/site-context'
import type { BotSeries, Overview, TopPage } from '@/lib/types'

const COLORS = ['#4f46e5', '#0ea5e9', '#10b981', '#f59e0b', '#ef4444', '#8b5cf6', '#ec4899', '#64748b']

function Stat({ label, value, icon: Icon, hint }: { label: string; value: number | string; icon: typeof Globe; hint?: string }) {
  return (
    <Card>
      <CardContent className="flex items-center justify-between p-6">
        <div>
          <p className="text-sm text-muted-foreground">{label}</p>
          <p className="mt-1 text-3xl font-bold">{value}</p>
          {hint && <p className="mt-1 text-xs text-muted-foreground">{hint}</p>}
        </div>
        <div className="rounded-full bg-muted p-3 text-muted-foreground">
          <Icon className="h-5 w-5" />
        </div>
      </CardContent>
    </Card>
  )
}

export default function Dashboard() {
  const { siteId } = useSites()
  const [days, setDays] = useState('14')

  const overview = useQuery({
    queryKey: ['overview', siteId],
    queryFn: () => api.get<Overview>('/dashboard/overview', { site_id: siteId }),
    refetchInterval: 30_000,
  })
  const articles = useQuery({
    queryKey: ['dash-articles', siteId, days],
    queryFn: () => api.get<{ items: { day: string; count: number }[] }>('/dashboard/articles', { site_id: siteId, days }),
  })
  const bots = useQuery({
    queryKey: ['dash-bots', siteId, days],
    queryFn: () => api.get<BotSeries>('/dashboard/bots', { site_id: siteId, days }),
  })
  const top = useQuery({
    queryKey: ['dash-top', siteId, days],
    queryFn: () => api.get<{ items: TopPage[] }>('/dashboard/top-pages', { site_id: siteId, days, limit: 15 }),
  })

  const run = useMutation({
    mutationFn: () => api.post('/scheduler/run'),
    onSuccess: () => toast.success('Scheduler tick started'),
    onError: (e) => toast.error(errMsg(e)),
  })

  const batchPush = useMutation({
    mutationFn: () => {
      if (!siteId) throw new Error('Select a site first')
      return api.post<{ articles_queued: number; topics_pushed: number }>(`/sites/${siteId}/push-urls`)
    },
    onSuccess: (res) => {
      toast.success(`Queued ${res.articles_queued} articles, pushed ${res.topics_pushed} topics`)
      overview.refetch()
    },
    onError: (e) => toast.error(errMsg(e)),
  })

  const o = overview.data
  const botNames = bots.data?.bots ?? []
  // recharts needs an explicit 0 for days without hits, otherwise the areas break
  const botChart = (bots.data?.series ?? []).map((p) => ({
    day: p.day.slice(5),
    ...Object.fromEntries(botNames.map((n) => [n, p.bots[n] ?? 0])),
  }))
  const categoryChart = (bots.data?.series ?? []).map((p) => ({
    day: p.day.slice(5),
    search: p.categories?.search ?? 0,
    ai: p.categories?.ai ?? 0,
    other: p.categories?.other ?? 0,
  }))
  const catTotals = bots.data?.category_totals
  const aiBots = botNames
    .filter((n) => bots.data?.bot_categories?.[n] === 'ai')
    .map((n) => ({ name: n, count: bots.data?.totals?.[n] ?? 0 }))
    .sort((a, b) => b.count - a.count)
  const aiMax = Math.max(1, ...aiBots.map((b) => b.count))
  const crawlTotal = (catTotals?.search ?? 0) + (catTotals?.ai ?? 0) + (catTotals?.other ?? 0)
  const aiShare = crawlTotal ? Math.round(((catTotals?.ai ?? 0) / crawlTotal) * 100) : 0

  return (
    <div>
      <PageHeader
        title="Dashboard"
        description="Content output, search engine and AI crawler activity"
        actions={
          <>
            <Select value={days} onValueChange={setDays}>
              <SelectTrigger className="w-[130px]">
                <SelectValue />
              </SelectTrigger>
              <SelectContent>
                <SelectItem value="7">Last 7 days</SelectItem>
                <SelectItem value="14">Last 14 days</SelectItem>
                <SelectItem value="30">Last 30 days</SelectItem>
                <SelectItem value="90">Last 90 days</SelectItem>
              </SelectContent>
            </Select>
            <Button
              variant="outline"
              onClick={() => batchPush.mutate()}
              disabled={batchPush.isPending || !siteId}
              title={!siteId ? 'Select a site to batch-push' : 'Push recent unpublished / failed URLs'}
            >
              <Upload /> 一键批量补推
            </Button>
            <Button variant="outline" onClick={() => run.mutate()} disabled={run.isPending}>
              <Play /> Run scheduler now
            </Button>
          </>
        }
      />

      <div className="grid gap-4 sm:grid-cols-2 xl:grid-cols-4">
        <Stat
          label="Human UV today"
          value={o?.uv_today ?? '-'}
          icon={Users}
          hint={`${o?.ip_hits_today ?? 0} page hits · goal ${o?.ip_goal ?? 3500} IP/day`}
        />
        <Stat
          label="IP goal progress"
          value={`${Math.min(100, Math.round(((o?.uv_today ?? 0) / (o?.ip_goal || 3500)) * 100))}%`}
          icon={Target}
          hint={`${o?.uv_today ?? 0} / ${o?.ip_goal ?? 3500} estimated UV`}
        />
        <Stat
          label="Push success rate"
          value={o?.push_total ? `${Math.round((o.push_success_rate ?? 0) * 100)}%` : '-'}
          icon={Search}
          hint={`${o?.push_success_count ?? 0}/${o?.push_total ?? 0} (IndexNow/Google/Baidu)`}
        />
        <Stat
          label="Original cover coverage"
          value={o?.cover_total ? `${Math.round((o.cover_rate ?? 0) * 100)}%` : '-'}
          icon={ImageIcon}
          hint={`${o?.cover_with ?? 0}/${o?.cover_total ?? 0} published · ${o?.topics ?? 0} topics`}
        />
        <Stat label="Sites" value={o?.sites ?? '-'} icon={Globe} />
        <Stat label="Published articles" value={o?.articles_published ?? '-'} icon={FileText} hint={`${o?.articles_today ?? 0} today`} />
        <Stat label="Drafts waiting" value={o?.articles_draft ?? '-'} icon={FileClock} />
        <Stat label="Pending keywords" value={o?.keywords?.pending ?? 0} icon={KeyRound} hint={`${o?.keywords?.failed ?? 0} failed`} />
        <Stat label="Published today" value={o?.articles_today ?? '-'} icon={CalendarCheck} />
        <Stat label="Search engine crawls today" value={o?.bot_hits_by_category_today?.search ?? '-'} icon={Search} />
        <Stat
          label="AI crawler hits today"
          value={o?.bot_hits_by_category_today?.ai ?? '-'}
          icon={Sparkles}
          hint="GPTBot, ClaudeBot, PerplexityBot, Bytespider…"
        />
        <Stat
          label="All bot hits today"
          value={o?.bot_hits_today ?? '-'}
          icon={Bot}
          hint={`${o?.bot_hits_by_category_today?.other ?? 0} from SEO tools / other bots`}
        />
      </div>

      <div className="mt-6 grid gap-6 xl:grid-cols-2">
        <Card>
          <CardHeader>
            <CardTitle>Articles published per day</CardTitle>
            <CardDescription>Daily output across the selected scope</CardDescription>
          </CardHeader>
          <CardContent className="h-72">
            <ResponsiveContainer width="100%" height="100%">
              <BarChart data={(articles.data?.items ?? []).map((p) => ({ ...p, day: p.day.slice(5) }))}>
                <CartesianGrid strokeDasharray="3 3" vertical={false} />
                <XAxis dataKey="day" tickLine={false} axisLine={false} fontSize={12} />
                <YAxis allowDecimals={false} tickLine={false} axisLine={false} fontSize={12} width={32} />
                <Tooltip />
                <Bar dataKey="count" name="Articles" fill="#4f46e5" radius={[4, 4, 0, 0]} />
              </BarChart>
            </ResponsiveContainer>
          </CardContent>
        </Card>

        <Card>
          <CardHeader>
            <CardTitle>Spider crawl trend</CardTitle>
            <CardDescription>Bot requests per day, by bot (search engines and AI crawlers)</CardDescription>
          </CardHeader>
          <CardContent className="h-72">
            {botNames.length === 0 ? (
              <div className="flex h-full items-center justify-center text-sm text-muted-foreground">
                No crawler visits recorded yet.
              </div>
            ) : (
              <ResponsiveContainer width="100%" height="100%">
                <AreaChart data={botChart}>
                  <CartesianGrid strokeDasharray="3 3" vertical={false} />
                  <XAxis dataKey="day" tickLine={false} axisLine={false} fontSize={12} />
                  <YAxis allowDecimals={false} tickLine={false} axisLine={false} fontSize={12} width={36} />
                  <Tooltip />
                  <Legend />
                  {botNames.map((n, i) => (
                    <Area
                      key={n}
                      type="monotone"
                      dataKey={n}
                      stackId="1"
                      stroke={COLORS[i % COLORS.length]}
                      fill={COLORS[i % COLORS.length]}
                      fillOpacity={0.35}
                    />
                  ))}
                </AreaChart>
              </ResponsiveContainer>
            )}
          </CardContent>
        </Card>

        <Card>
          <CardHeader>
            <CardTitle>Search engines vs AI crawlers</CardTitle>
            <CardDescription>
              {crawlTotal
                ? `${catTotals?.search ?? 0} search · ${catTotals?.ai ?? 0} AI (${aiShare}%) · ${catTotals?.other ?? 0} other`
                : 'Traditional search engine crawls compared with LLM / answer-engine crawlers'}
            </CardDescription>
          </CardHeader>
          <CardContent className="h-72">
            {crawlTotal === 0 ? (
              <div className="flex h-full items-center justify-center text-sm text-muted-foreground">
                No crawler visits recorded yet.
              </div>
            ) : (
              <ResponsiveContainer width="100%" height="100%">
                <AreaChart data={categoryChart}>
                  <CartesianGrid strokeDasharray="3 3" vertical={false} />
                  <XAxis dataKey="day" tickLine={false} axisLine={false} fontSize={12} />
                  <YAxis allowDecimals={false} tickLine={false} axisLine={false} fontSize={12} width={36} />
                  <Tooltip />
                  <Legend />
                  <Area type="monotone" dataKey="search" name="Search engines" stroke="#0ea5e9" fill="#0ea5e9" fillOpacity={0.3} />
                  <Area type="monotone" dataKey="ai" name="AI crawlers" stroke="#8b5cf6" fill="#8b5cf6" fillOpacity={0.3} />
                  <Area type="monotone" dataKey="other" name="Other bots" stroke="#94a3b8" fill="#94a3b8" fillOpacity={0.15} />
                </AreaChart>
              </ResponsiveContainer>
            )}
          </CardContent>
        </Card>

        <Card>
          <CardHeader>
            <CardTitle>AI crawler breakdown</CardTitle>
            <CardDescription>Which AI / LLM bots read your content (GEO visibility), selected period</CardDescription>
          </CardHeader>
          <CardContent className="h-72 overflow-y-auto">
            {aiBots.length === 0 ? (
              <div className="flex h-full items-center justify-center text-center text-sm text-muted-foreground">
                No AI crawler visits yet. Make sure /llms.txt is reachable and robots.txt does not block GPTBot / ClaudeBot.
              </div>
            ) : (
              <ul className="space-y-3">
                {aiBots.map((b) => (
                  <li key={b.name} className="space-y-1">
                    <div className="flex items-center justify-between text-sm">
                      <span className="font-medium">{b.name}</span>
                      <span className="text-muted-foreground">{b.count}</span>
                    </div>
                    <div className="h-2 rounded-full bg-muted">
                      <div className="h-2 rounded-full bg-violet-500" style={{ width: `${(b.count / aiMax) * 100}%` }} />
                    </div>
                  </li>
                ))}
              </ul>
            )}
          </CardContent>
        </Card>
      </div>

      <Card className="mt-6">
        <CardHeader>
          <CardTitle>Most crawled pages</CardTitle>
          <CardDescription>Pages search engine bots requested most often</CardDescription>
        </CardHeader>
        <CardContent>
          <Table>
            <TableHeader>
              <TableRow>
                <TableHead>Site</TableHead>
                <TableHead>Path</TableHead>
                <TableHead className="text-right">Bot hits</TableHead>
                <TableHead>Last crawled</TableHead>
              </TableRow>
            </TableHeader>
            <TableBody>
              {(top.data?.items ?? []).map((r) => (
                <TableRow key={`${r.site_id}-${r.path}`}>
                  <TableCell className="text-muted-foreground">{r.domain}</TableCell>
                  <TableCell className="max-w-[420px] truncate font-mono text-xs">{r.path}</TableCell>
                  <TableCell className="text-right font-medium">{r.count}</TableCell>
                  <TableCell>{r.last_crawled}</TableCell>
                </TableRow>
              ))}
              {!top.data?.items?.length && <EmptyRow cols={4} loading={top.isLoading} text="No crawler visits recorded yet." />}
            </TableBody>
          </Table>
        </CardContent>
      </Card>
    </div>
  )
}
