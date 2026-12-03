export interface Site {
  id: number
  domain: string
  name: string
  theme_name: string
  tdk_title: string
  tdk_description: string
  tdk_keywords: string
  language: string
  google_analytics_id: string
  indexnow_key: string
  status: 'active' | 'disabled'
  daily_publish_count: number
  auto_generate: boolean
  push_indexnow: boolean
  push_google: boolean
  push_baidu: boolean
  has_baidu_token: boolean
  baidu_token_masked: string
  prompt_profile: string
  target_market: Market
  cta_title: string
  cta_button_text: string
  cta_url: string
  meta_pixel_id: string
  tiktok_pixel_id: string
  custom_head_code: string
  auto_social: boolean
  webhook_url: string
  has_webhook_secret: boolean
  webhook_secret_masked: string
  image_style: string
  created_at: string
  updated_at: string
}

export type Market = 'cn' | 'global'

export interface SocialNote {
  title: string
  body: string
  tags?: string[]
}

export interface VideoScript {
  title?: string
  hook: string
  body: string
  ending: string
  hashtags?: string[]
}

export interface SocialPack {
  market: Market
  generated_at: string
  xiaohongshu?: SocialNote
  douyin_script?: VideoScript
  zhihu_baijia?: SocialNote
  shorts_script?: VideoScript
  reddit_post?: { subreddit?: string; title: string; body: string }
  pinterest_pin?: { title: string; description: string; keywords?: string[] }
  x_thread?: string[]
}

export interface PromptProfile {
  id: string
  label: string
  description: string
  market: Market | ''
  drama_kind?: 'series' | 'list'
}

export interface DramaMeta {
  kind: 'series' | 'list'
  title?: string
  alternate_name?: string
  genres?: string[]
  episodes?: number
  cast?: string[]
  platforms?: string[]
  tropes?: string[]
  summary?: string
  items?: { title: string; genre?: string; platform?: string }[]
}

export type SiteInput = Partial<
  Omit<
    Site,
    'id' | 'created_at' | 'updated_at' | 'has_baidu_token' | 'baidu_token_masked' | 'has_webhook_secret' | 'webhook_secret_masked'
  >
> & {
  baidu_token?: string
  clear_baidu_token?: boolean
  webhook_secret?: string
  clear_webhook_secret?: boolean
}

/** Outcome of POST /sites/:id/test-webhook (one attempt, no retries). */
export interface WebhookTestResult {
  ok: boolean
  status_code: number
  attempts: number
  duration_ms: number
  response: string
  error?: string
  signed: boolean
  delivery_id: string
}

export interface WebhookLog {
  id: number
  site_id: number
  article_id: number
  event: string
  target_url: string
  status_code: number
  duration_ms: number
  attempt: number
  error_msg: string
  response_snippet: string
  created_at: string
}

export type KeywordStatus = 'pending' | 'generating' | 'drafted' | 'published' | 'failed'
export type Intent = 'informational' | 'commercial'

export interface Keyword {
  id: number
  site_id: number
  keyword: string
  intent: Intent
  cluster_group: string
  status: KeywordStatus
  priority: number
  error_msg: string
  created_at: string
}

export interface FAQ {
  question: string
  answer: string
}

export interface Article {
  id: number
  site_id: number
  keyword_id: number
  slug: string
  title: string
  meta_description: string
  content_html?: string
  content_markdown?: string
  cover_image_url: string
  faq_json: FAQ[]
  status: 'draft' | 'published'
  published_at: string | null
  category: string
  tags: string
  prompt_profile: string
  drama?: DramaMeta | null
  social?: SocialPack | null
  created_at: string
  updated_at: string
}

export interface Paged<T> {
  items: T[]
  total: number
  page: number
  page_size: number
}

export interface Overview {
  sites: number
  keywords: Partial<Record<KeywordStatus, number>>
  articles_published: number
  articles_draft: number
  articles_today: number
  bot_hits_today: number
  bot_hits_by_category_today: Record<BotCategory, number>
  uv_today?: number
  ip_hits_today?: number
  ip_goal?: number
  push_success_rate?: number
  push_success_count?: number
  push_total?: number
  cover_with?: number
  cover_total?: number
  cover_rate?: number
  topics?: number
}

/** search = traditional engines, ai = LLM / answer-engine crawlers, other = SEO tools etc. */
export type BotCategory = 'search' | 'ai' | 'other'

export interface BotSeries {
  series: { day: string; total: number; bots: Record<string, number>; categories: Record<BotCategory, number> }[]
  bots: string[]
  totals: Record<string, number>
  bot_categories: Record<string, BotCategory>
  category_totals: Record<BotCategory, number>
}

export interface TopPage {
  site_id: number
  domain: string
  path: string
  count: number
  last_crawled: string
}

export interface PushLog {
  id: number
  site_id: number
  article_id: number
  engine: string
  url: string
  success: boolean
  response: string
  created_at: string
}

export interface Settings {
  llm: {
    base_url: string
    model: string
    temperature: number
    max_tokens: number
    api_key_set: boolean
    api_key_masked: string
  }
  push: { google_configured: boolean; google_client_email: string }
  content: { cover_image_template: string; keyword_blacklist?: string }
  image?: {
    base_url: string
    model: string
    api_key_set: boolean
    api_key_masked: string
    styles: string[]
  }
}
