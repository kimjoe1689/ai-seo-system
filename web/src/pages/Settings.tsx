import { useEffect, useState } from 'react'
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { CheckCircle2, Loader2, X, XCircle, Zap } from 'lucide-react'
import { toast } from 'sonner'

import { Field, PageHeader, errMsg } from '@/components/common'
import { Button } from '@/components/ui/button'
import { Card, CardContent, CardDescription, CardHeader, CardTitle } from '@/components/ui/card'
import { Input, Textarea } from '@/components/ui/input'
import { Tabs, TabsContent, TabsList, TabsTrigger } from '@/components/ui/tabs'
import { api, tokenStore } from '@/lib/api'
import type { Settings as SettingsData } from '@/lib/types'

interface TestResult {
  ok: boolean
  reply?: string
  error?: string
  endpoint: string
  model: string
  latency_ms: number
}

const PRESETS = [
  { label: 'OpenAI', base: 'https://api.openai.com/v1', model: 'gpt-4o-mini' },
  { label: 'DeepSeek', base: 'https://api.deepseek.com/v1', model: 'deepseek-chat' },
  { label: 'OpenRouter (Claude etc.)', base: 'https://openrouter.ai/api/v1', model: 'anthropic/claude-3.5-sonnet' },
]

function LLMTab({ settings }: { settings: SettingsData }) {
  const qc = useQueryClient()
  const [baseUrl, setBaseUrl] = useState(settings.llm.base_url)
  const [apiKey, setApiKey] = useState('')
  const [clearKey, setClearKey] = useState(false)
  const [model, setModel] = useState(settings.llm.model)
  const [temperature, setTemperature] = useState(settings.llm.temperature)
  const [maxTokens, setMaxTokens] = useState(settings.llm.max_tokens)
  const [result, setResult] = useState<TestResult | null>(null)

  const save = useMutation({
    mutationFn: () =>
      api.put<SettingsData>('/settings', {
        llm: { base_url: baseUrl, api_key: apiKey, clear_api_key: clearKey, model, temperature, max_tokens: maxTokens },
        content: { cover_image_template: settings.content.cover_image_template },
      }),
    onSuccess: () => {
      toast.success('LLM settings saved')
      setApiKey('')
      setClearKey(false)
      qc.invalidateQueries({ queryKey: ['settings'] })
    },
    onError: (e) => toast.error(errMsg(e)),
  })

  const test = useMutation({
    mutationFn: () => api.post<TestResult>('/settings/llm/test', { base_url: baseUrl, api_key: apiKey, model }),
    onSuccess: setResult,
    onError: (e) => toast.error(errMsg(e)),
  })

  return (
    <Card>
      <CardHeader>
        <CardTitle>LLM endpoint</CardTitle>
        <CardDescription>
          Any OpenAI-compatible <code>/chat/completions</code> API: OpenAI, DeepSeek, Claude through a gateway, or a relay station.
        </CardDescription>
      </CardHeader>
      <CardContent className="space-y-4">
        <div className="flex flex-wrap gap-2">
          {PRESETS.map((p) => (
            <Button
              key={p.label}
              type="button"
              variant="outline"
              size="sm"
              onClick={() => {
                setBaseUrl(p.base)
                setModel(p.model)
              }}
            >
              {p.label}
            </Button>
          ))}
        </div>
        <div className="grid gap-4 sm:grid-cols-2">
          <Field label="Base URL" hint="Ends with /v1 for most providers" className="sm:col-span-2">
            <Input value={baseUrl} onChange={(e) => setBaseUrl(e.target.value)} />
          </Field>
          <Field
            label="API key"
            hint={
              clearKey
                ? '保存后将清除已配置的 API Key'
                : settings.llm.api_key_set
                  ? `已配置 (${settings.llm.api_key_masked})，留空保持不变`
                  : 'Not configured yet'
            }
            className="sm:col-span-2"
          >
            <div className="flex gap-2">
              <Input
                type="password"
                autoComplete="off"
                value={apiKey}
                onChange={(e) => {
                  setApiKey(e.target.value)
                  setClearKey(false)
                }}
                placeholder={
                  settings.llm.api_key_set && !clearKey ? `已配置 (${settings.llm.api_key_masked})，留空保持不变` : 'sk-…'
                }
              />
              {settings.llm.api_key_set && !clearKey && (
                <Button
                  type="button"
                  variant="ghost"
                  className="shrink-0 text-destructive"
                  onClick={() => {
                    setApiKey('')
                    setClearKey(true)
                  }}
                >
                  <X /> 清除密钥
                </Button>
              )}
            </div>
          </Field>
          <Field label="Model">
            <Input value={model} onChange={(e) => setModel(e.target.value)} />
          </Field>
          <div className="grid grid-cols-2 gap-4">
            <Field label="Temperature">
              <Input type="number" step={0.1} min={0} max={2} value={temperature} onChange={(e) => setTemperature(Number(e.target.value))} />
            </Field>
            <Field label="Max tokens" hint="0 = provider default">
              <Input type="number" min={0} value={maxTokens} onChange={(e) => setMaxTokens(Number(e.target.value))} />
            </Field>
          </div>
        </div>

        {result && (
          <div
            className={`flex items-start gap-2 rounded-md border p-3 text-sm ${result.ok ? 'border-emerald-200 bg-emerald-50 text-emerald-900' : 'border-red-200 bg-red-50 text-red-900'}`}
          >
            {result.ok ? <CheckCircle2 className="mt-0.5 h-4 w-4 shrink-0" /> : <XCircle className="mt-0.5 h-4 w-4 shrink-0" />}
            <div className="min-w-0">
              <p className="font-medium">{result.ok ? `Connected (${result.latency_ms} ms)` : 'Connection failed'}</p>
              <p className="break-words text-xs opacity-80">
                {result.endpoint} · {result.model}
              </p>
              <p className="break-words text-xs">{result.ok ? `Model replied: ${result.reply}` : result.error}</p>
            </div>
          </div>
        )}

        <div className="flex gap-2">
          <Button onClick={() => save.mutate()} disabled={save.isPending}>
            {save.isPending && <Loader2 className="animate-spin" />} Save
          </Button>
          <Button variant="outline" onClick={() => test.mutate()} disabled={test.isPending}>
            {test.isPending ? <Loader2 className="animate-spin" /> : <Zap />} Test connection
          </Button>
        </div>
      </CardContent>
    </Card>
  )
}

function PushTab({ settings }: { settings: SettingsData }) {
  const qc = useQueryClient()
  const [json, setJson] = useState('')
  const save = useMutation({
    mutationFn: () =>
      api.put('/settings', {
        llm: { ...settings.llm, api_key: '' },
        push: { google_service_account_json: json },
        content: settings.content,
      }),
    onSuccess: () => {
      toast.success('Google credentials saved')
      setJson('')
      qc.invalidateQueries({ queryKey: ['settings'] })
    },
    onError: (e) => toast.error(errMsg(e)),
  })

  const clear = useMutation({
    mutationFn: () =>
      api.put('/settings', {
        llm: { ...settings.llm, api_key: '' },
        push: { clear_google_service_account: true },
        content: settings.content,
      }),
    onSuccess: () => {
      toast.success('Google credentials cleared')
      setJson('')
      qc.invalidateQueries({ queryKey: ['settings'] })
    },
    onError: (e) => toast.error(errMsg(e)),
  })

  return (
    <Card>
      <CardHeader>
        <CardTitle>Search engine push</CardTitle>
        <CardDescription>
          IndexNow needs no credentials (each site gets its own key file). Switch engines on or off per site in <b>Sites</b>. Baidu uses
          the token configured on the site.
        </CardDescription>
      </CardHeader>
      <CardContent className="space-y-4">
        <Field
          label="Google Indexing API service account (JSON)"
          hint={
            settings.push.google_configured
              ? `已配置 (${settings.push.google_client_email})，留空保持不变。粘贴新 JSON 可覆盖。`
              : 'Create a service account, enable the Indexing API, and add its email as an Owner in Search Console.'
          }
        >
          <Textarea
            rows={8}
            className="font-mono text-xs"
            value={json}
            onChange={(e) => setJson(e.target.value)}
            placeholder={
              settings.push.google_configured
                ? `已配置 (${settings.push.google_client_email})，留空保持不变`
                : '{"type":"service_account","client_email":"…","private_key":"…"}'
            }
          />
        </Field>
        <div className="flex gap-2">
          <Button onClick={() => save.mutate()} disabled={save.isPending || !json.trim()}>
            {save.isPending && <Loader2 className="animate-spin" />} Save credentials
          </Button>
          {settings.push.google_configured && (
            <Button variant="ghost" className="text-destructive" onClick={() => clear.mutate()} disabled={clear.isPending}>
              {clear.isPending ? <Loader2 className="animate-spin" /> : <X />} 清除凭证
            </Button>
          )}
        </div>
      </CardContent>
    </Card>
  )
}

function ContentTab({ settings }: { settings: SettingsData }) {
  const qc = useQueryClient()
  const [tpl, setTpl] = useState(settings.content.cover_image_template)
  const save = useMutation({
    mutationFn: () =>
      api.put('/settings', { llm: { ...settings.llm, api_key: '' }, content: { cover_image_template: tpl } }),
    onSuccess: () => {
      toast.success('Saved')
      qc.invalidateQueries({ queryKey: ['settings'] })
    },
    onError: (e) => toast.error(errMsg(e)),
  })
  return (
    <Card>
      <CardHeader>
        <CardTitle>Content</CardTitle>
        <CardDescription>Optional settings for generated articles.</CardDescription>
      </CardHeader>
      <CardContent className="space-y-4">
        <Field
          label="Cover image URL template"
          hint="Placeholders: {slug}, {keyword}. Example: https://picsum.photos/seed/{slug}/1200/630. Leave empty for no cover."
        >
          <Input value={tpl} onChange={(e) => setTpl(e.target.value)} />
        </Field>
        <Button onClick={() => save.mutate()} disabled={save.isPending}>
          {save.isPending && <Loader2 className="animate-spin" />} Save
        </Button>
      </CardContent>
    </Card>
  )
}

function AccountTab() {
  const [oldPw, setOldPw] = useState('')
  const [newPw, setNewPw] = useState('')
  const save = useMutation({
    mutationFn: () =>
      api.post<{ ok: boolean; token: string }>('/auth/password', { old_password: oldPw, new_password: newPw }),
    onSuccess: (res) => {
      // The old token was revoked by the password change; keep this session alive with the new one.
      tokenStore.set(res.token)
      toast.success('Password changed')
      setOldPw('')
      setNewPw('')
    },
    onError: (e) => toast.error(errMsg(e)),
  })
  return (
    <Card>
      <CardHeader>
        <CardTitle>Change password</CardTitle>
      </CardHeader>
      <CardContent className="max-w-sm space-y-4">
        <Field label="Current password">
          <Input type="password" autoComplete="current-password" value={oldPw} onChange={(e) => setOldPw(e.target.value)} />
        </Field>
        <Field label="New password" hint="At least 8 characters">
          <Input type="password" autoComplete="new-password" value={newPw} onChange={(e) => setNewPw(e.target.value)} />
        </Field>
        <Button onClick={() => save.mutate()} disabled={save.isPending || !oldPw || newPw.length < 8}>
          {save.isPending && <Loader2 className="animate-spin" />} Update password
        </Button>
      </CardContent>
    </Card>
  )
}

export default function Settings() {
  const { data } = useQuery({ queryKey: ['settings'], queryFn: () => api.get<SettingsData>('/settings') })
  // Re-mount the forms when stored values change (e.g. after saving the key).
  const [version, setVersion] = useState(0)
  useEffect(() => setVersion((v) => v + 1), [data])

  return (
    <div>
      <PageHeader title="Settings" description="LLM provider, search engine push credentials and account." />
      {!data ? (
        <div className="flex h-40 items-center justify-center text-muted-foreground">
          <Loader2 className="animate-spin" />
        </div>
      ) : (
        <Tabs defaultValue="llm" className="max-w-3xl">
          <TabsList>
            <TabsTrigger value="llm">LLM</TabsTrigger>
            <TabsTrigger value="push">Search push</TabsTrigger>
            <TabsTrigger value="content">Content</TabsTrigger>
            <TabsTrigger value="account">Account</TabsTrigger>
          </TabsList>
          <TabsContent value="llm">
            <LLMTab key={version} settings={data} />
          </TabsContent>
          <TabsContent value="push">
            <PushTab key={version} settings={data} />
          </TabsContent>
          <TabsContent value="content">
            <ContentTab key={version} settings={data} />
          </TabsContent>
          <TabsContent value="account">
            <AccountTab />
          </TabsContent>
        </Tabs>
      )}
    </div>
  )
}
