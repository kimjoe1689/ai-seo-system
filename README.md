# AI SEO 自动化与多站点流量系统

单人可维护、低成本的多站点 SEO 内容系统:多域名站群、AI 自动出稿、自动推送收录、蜘蛛/流量监控。

- 后端:Go 1.23+ · Gin · GORM · PostgreSQL(开发可用 SQLite)· Redis + Asynq(可选)
- 前台:Go `html/template` SSR,按 `Host` 区分站点,每站可切换 6 套主题(见下文"前台主题")
- 后台:React 18 + Vite + TypeScript + Tailwind + shadcn/ui,访问 `/admin`

## 快速开始(零配置)

不需要 Postgres 和 Redis,默认使用 SQLite 和进程内队列。

```bash
cp .env.example .env     # 可选
make run                 # = go run ./cmd/server
```

- 前台示例站:http://localhost:8080/
- 后台:http://localhost:8080/admin(默认账号 `admin` / `admin123456`,首次启动自动创建)
- 首次启动会写入 `localhost` 演示站点、2 篇文章和 5 个待生成关键词

后台前端需要构建一次(需要 Node 18+):

```bash
make web-install && make web-build   # 产物在 web/dist,由 Go 服务托管
make web-dev                         # 或热更新开发,/api 代理到 :8080
```

然后在 **设置** 页填写 LLM(任何 OpenAI 兼容接口:base URL、API Key、模型),
点"测试"确认可用。未配置 API Key 时,定时任务不会生成文章。

## Docker 部署

```bash
export JWT_SECRET=$(openssl rand -hex 32)
export ADMIN_PASSWORD='换成强密码'
docker compose up -d --build        # app + postgres + redis
```

`docker-compose.yml` 里有一个注释掉的独立 `worker` 服务,需要时再启用。加上 `--profile automation` 会同时启动 n8n(见下文 Webhook 一节)。

生产反代与自动 HTTPS 模板见 `deploy/` 目录:
- `deploy/caddy/Caddyfile`:Caddy 自动签发证书,覆盖中控后台独立域名、n8n 独立域名(自动支持 WebSocket)和多站点 SEO 站群(`Host` / `X-Real-IP` / `X-Forwarded-Proto` 透传)。
- `deploy/nginx/ai-seo.conf`:Nginx + Certbot 对应配置模板(含 n8n WebSocket 升级头)。

停机(`SIGTERM`)时依次:停止接收 HTTP 请求并等待进行中的请求(15 秒) → 停止任务队列 → 排空 Webhook 投递(30 秒) → 写入剩余的爬虫日志。compose 为 app 设置了 `stop_grace_period: 50s`。

## 多站点与域名

1. 后台 **站点** 页新增站点,填写域名(如 `example.com`),选择主题、语言、每日发布数、Prompt 模板、目标市场和 CTA。
2. 把域名 A/CNAME 解析到服务器,前面用 Caddy / Nginx / Cloudflare 终止 TLS,**保留原始 Host 头**转发到 `:8080`。
3. 路由规则:`/api`、`/admin` 走系统;其余按 `Host` 匹配站点,`www.` 前缀自动当作别名。未知域名返回 404。

前台 URL:`/`、`/category/<name>`、`/tag/<name>`(`noindex,follow`)、`/post/<slug>`、`/sitemap.xml`、`/robots.txt`、`/<indexnow-key>.txt`。

## 流量放大能力(本轮)

- **原创封面图**:文章/专题缺封面时自动用纯 Go 渲染 1200×630 图(6 套风格),可选 OpenAI 兼容生图 API,失败回退本地渲染;静态路径 `/assets/covers/...`
- **词库清洗与专题页**:导入时自动聚类 `cluster_group`、垂类打标、敏感词黑名单;每个词簇生成 `/topic/:slug` 聚合页并进入 sitemap / llms.txt
- **建站技能包**:后台 Blueprints 页一键套用 `cn-video-hub` / `cn-comic-hub` / `cn-drama-fast` / `global-drama-pro`
- **仪表盘**:真人 UV/IP 估算、推送成功率、原创图覆盖率(对照 3500 IP/天目标)

## 内容流水线

关键词(导入 CSV/文本,或 LLM 扩展长尾)→ 状态 `pending` → `generating` → `drafted` → `published`(失败为 `failed`,可重试)。

生成:大纲 → 正文(自动内链)→ meta description + 3~5 条 FAQ。
调度器按固定间隔(默认 5 分钟)对每个启用的站点执行一次:

- **滴灌发布**:按"每日发布数"在一天内均匀放出草稿
- **补库存**:保持约一天的草稿缓冲,自动把 pending 关键词排入生成队列
- 每天清理 90 天前的蜘蛛日志

### Prompt 模板(站点级 `prompt_profile`)

| 模板 | 市场 | 用途 |
| --- | --- | --- |
| `default` | 按语言 | 通用 SEO 文章(原有行为) |
| `cn_drama_guide` | `cn` | 单部短剧攻略/结局解析:首段 ≤120 字、速览表格、剧透预警、固定 4 条 FAQ |
| `cn_drama_listicle` | `cn` | 短剧合集推荐:速览表 + 每部 H2(核心设定/推荐理由/名场面)+ 选剧建议 |
| `global_drama_watch` | `global` | 单部短剧 Where to Watch / Ending Explained,面向 Google |
| `global_drama_listicle` | `global` | Best dramas like X 合集:对比表 + 逐部点评 + 观看指南 |

- `target_market`(`cn` / `global`)决定面向百度还是 Google 的写作提示;留空时取模板的市场,再按语言推断。
- 所有模板都会过滤 AI 套话("总而言之""不可否认""delve into""tapestry" 等);短剧模板额外删除盗版/网盘/免费下载类句子。
- 短剧模板会让 LLM 额外输出结构化剧集信息(片名、集数、演员、平台、题材、合集条目),存入文章 `drama_json` 字段,用于主题信息框和 JSON-LD。

### CTA 引流卡片

站点填写 `cta_title` / `cta_button_text` / `cta_url` 后,由**模板层**在正文约 40% 处(优先 H2 边界)和 FAQ 之前各插入一次,LLM 不写任何链接。
链接自动追加 `utm_source=<域名>&utm_medium=seo&utm_campaign=cta&utm_content=mid|end`(已有 `utm_source` 时不改),并带 `rel="nofollow noopener"`。标题和按钮留空时使用主题语言的默认文案;URL 留空则不显示。

**广告归因透传**:访客落地 URL 上的 `utm_source` / `utm_medium` / `utm_campaign` / `fbclid` / `ttclid` / `gclid` 会带到 CTA 链接上。优先级:

1. `cta_url` 里手写的参数永远保留(不覆盖站长的默认统计);
2. 否则访客的 utm 参数替换系统默认的 `seo` / `cta` / 域名;
3. `utm_content` 始终是卡片位置(`mid` / `end`);点击 ID 原样追加。

超过 512 字符或含控制字符的值会被忽略。带归因参数的文章页不走页面缓存,响应头为 `Cache-Control: private, no-store`,避免一个访客的参数被缓存给其他人。

### 社媒分发包

每篇文章可生成一份多平台文案,存在 `articles.social_snippets_json`,**一次 LLM 调用**按站点市场输出:

| 市场 | 平台 |
| --- | --- |
| `cn` | `xiaohongshu`(标题 + Emoji 分段 + 剧情钩子 + 8 个话题)、`douyin_script`(30–45 秒口播:前 3 秒钩子 / 中段反转 / 结尾悬念引导评论或搜剧名)、`zhihu_baijia`(问答/测评体) |
| `global` | `shorts_script`(Hook / Cliffhanger / CTA)、`reddit_post`(Title + Body)、`pinterest_pin`、`x_thread`(3 条推文 + 话题) |

- 手动:后台文章列表的"社媒分发"按钮(分平台 Tab、一键复制、重新生成),或 `POST /api/v1/articles/:id/generate-social`。
- 自动:站点开启 `auto_social` 后,文章发布时异步生成(已有分发包则不重复生成)。
- 文案中的文章链接统一用占位符 `{link}`;后台复制时可自动替换为文章地址。同样会过滤 AI 套话和盗版类句子。
- 生成分发包不会改变文章的 `updated_at` / `dateModified`。

### Webhook

站点填写 `webhook_url` 后异步 `POST` JSON(请求头 `X-AISEO-Event`、`X-AISEO-Delivery`):

- `social.generated`:已发布文章生成(或重新生成)分发包后发送;
- `article.published`:发布时,如果不会生成分发包(未开 `auto_social`、LLM 未配置或已有分发包)则立即发送。

```json
{
  "event": "article.published",
  "timestamp": "2026-11-28T12:00:00Z",
  "site": { "id": 1, "domain": "example.com", "name": "站点名称", "target_market": "global", "language": "en" },
  "article": {
    "id": 101, "title": "文章标题", "slug": "article-slug", "url": "https://example.com/post/article-slug",
    "meta_description": "摘要", "cover_image_url": "https://...", "published_at": "2026-11-28T12:00:00Z",
    "category": "...", "tags": ["..."], "drama": { }
  },
  "social_snippets": {
    "xiaohongshu": "", "douyin_script": "", "zhihu_baijia": "",
    "shorts_script": "[Hook]\n...\n\n[Cliffhanger]\n...\n\n[CTA]\n...\n\n#...",
    "reddit_post": "标题\n\n正文", "pinterest_pin": "标题\n\n描述\n\n关键词",
    "x_thread": ["推文1", "推文2", "推文3 https://example.com/post/article-slug"]
  },
  "social_pack": { "market": "global", "reddit_post": { "subreddit": "...", "title": "...", "body": "..." } }
}
```

- 时间统一为 UTC 秒级 RFC 3339。`social_snippets` 的 7 个键始终存在:另一市场的平台为空字符串,没有分发包时 `x_thread` 为 `[]`。
- 推送内容里的 `{link}` 已替换成文章地址,数据库中仍保留占位符。
- `social_pack` 是结构化原文(例如 Reddit 的标题和正文分开),供需要逐字段调用平台 API 的流程使用;`category` / `tags` / `drama` / `language` 是在标准结构上追加的字段。

**签名**:站点填写可选的 `webhook_secret` 后,每次投递带 `X-Webhook-Signature: sha256=<hex>`,即对原始请求体做 HMAC-SHA256。请求体关闭了 HTML 转义,在 n8n 里用 `JSON.stringify(body)` 重新序列化也能得到相同字节。

**投递保证**:
- 单次超时 10 秒。超时、网络错误、5xx、408、425、429 按 2s / 5s / 15s 最多重试 3 次(`Retry-After` 更长时以它为准);其他 4xx 和 3xx 不重试,也不跟随重定向。
- 全进程共用一个连接池,同时进行的请求最多 16 个。
- 进程内队列模式下,投递由 16 个 worker + 1024 缓冲的独立池执行,不占用文章生成 worker;Redis 模式下是 Asynq 持久任务。
- 停机时最多等待 30 秒,让排队和进行中的投递完成。
- 投递语义是"至少一次",可用 `X-AISEO-Delivery`(重试时不变)去重。结果写入文章推送日志(引擎 `webhook`)。

**联调与日志**:
- 站点编辑页 Webhook URL 旁的「发送测试」按钮调用 `POST /api/v1/sites/:id/test-webhook`,用表单里尚未保存的 URL 发送一条模拟的 `article.published`(带 `"test": true`,不重试),返回接收方状态码、耗时和响应摘要。如果表单未填写新的 `webhook_secret`,自动回退使用数据库已保存的密钥签名(显式传 `clear_webhook_secret: true` 则不签名)。
- 每次正式投递和测试投递都会写入 `webhook_logs` 表(自动迁移,每日自动清理 14 天前的旧日志)。后台站点列表的「投递日志」按钮(`GET /api/v1/sites/:id/webhook-logs`)展示最近 50 条投递记录与响应摘要,方便真实 n8n 联调排错。

**敏感密钥脱敏**:
- 所有后台 GET 接口均不返回明文密钥(`webhook_secret`、`baidu_token`、`api_key`、Google 服务账号 JSON),仅返回 `has_*` / `*_configured` 布尔值与掩码预览(如 `****a1b2`)。
- 更新接口(PUT)收到空值或原掩码时**保留数据库原密钥不变**;仅提交新值时覆盖,并支持 `clear_webhook_secret` / `clear_baidu_token` / `clear_api_key` / `clear_google_service_account` 显式清空。

### 短剧剧名一键拓词

关键词页提供「短剧剧名一键拓词」入口(`POST /api/v1/keywords/expand-drama`),每行输入一个剧名,按站点 `target_market` 批量套用高意图长尾词公式并自动去重入库:
- `cn`:`《剧名》大结局是什么`、`《剧名》剧情介绍`、`《剧名》演员表男女主是谁`、`《剧名》全集分集剧情`
- `global`:`where to watch [Drama] full episodes`、`[Drama] ending explained`、`[Drama] cast and characters`、`[Drama] review and plot`

### n8n → Telegram / X

- `automation/n8n/ai-seo-to-telegram-x.json` 是可直接导入的工作流:Webhook(`POST /ai-seo-publish`) → Telegram → IF(`global` 且 `x_thread` 非空、非测试) → Code(按 X 的 280 加权字符截断首条推文并拼接文章链接) → X。
- `docker compose --profile automation up -d` 启动可选的 n8n 服务,数据保存在 `./data/n8n`。
- 部署、Telegram / X 凭证申请、联调和排障见单文件文档 [`docs/automation-sop.html`](docs/automation-sop.html),浏览器直接打开即可。

## 前台主题

| 主题 | 风格 |
| --- | --- |
| `default` / `magazine` | 原有主题(Tailwind) |
| `cinema-dark` | 暗色影院风,金/红强调色,海报墙,沉浸式文章头 |
| `wiki-guide` | 百科攻略风,左侧吸附目录,右侧"剧集速览"信息框 + 热门短剧 |
| `editorial-minimal` | 米白底衬线体单栏,无侧栏,适合长文 |
| `portal-grid` | 门户资讯风,多栏信息流,今日热播榜 + 标签云 |

4 套新主题使用内联 CSS、无 JS 框架,DOM 结构和类名互不相同。"热门/热播榜"按最近发布排序(系统不统计真人 PV)。

后台 **文章** 列表的"前台预览"按钮会生成 2 小时有效的签名链接(`/api/v1/preview/articles/:id?exp=&sig=`,HMAC 使用 `JWT_SECRET`),草稿也可预览,可临时切换主题;预览页带 `noindex` 且不缓存。

## 技术 SEO

- 按 Host 动态生成并缓存的 sitemap 和 robots.txt;单站 URL 超过 5 万条时,`/sitemap.xml` 自动变为 sitemap index,分页为 `/sitemap-1.xml` …
- Article、FAQPage、BreadcrumbList JSON-LD、canonical
- 6 套主题共用 `templates/_shared/seo.html`:`robots max-image-preview:large`(Google Discover 大图)、完整 OG(title / description / type / url / image / site_name,文章页带 `article:*`)和 Twitter Card(`summary_large_image`)
- 文章没有封面时,`og:image` 使用按域名配色自动生成的 1200×630 占位图 `/og-default.png`;想上 Discover 建议配置真实封面
- 带剧集信息的文章额外输出 `TVSeries`(单剧,Article 通过 `about` 关联)或 `ItemList`(合集)JSON-LD
- 发布后异步推送:IndexNow、Google Indexing API(服务账号 JSON 在设置页填写)、百度主动推送;每站可独立开关,推送结果见文章页的推送日志

### GEO(AI 搜索优化)与订阅源

以下文件均按 Host 动态生成,缓存时间与 sitemap 相同,发布新文章时失效:

| 路径 | 内容 |
| --- | --- |
| `/llms.txt` | 站点简介、核心分类、最新 50 篇(标题、URL、一句话摘要),遵循 [llmstxt.org](https://llmstxt.org) 格式 |
| `/llms-full.txt` | 同上 + 每篇正文 Markdown 和 FAQ(上限 3MB) |
| `/rss.xml` | RSS 2.0,最新 50 篇,含摘要、封面(`enclosure` + `media:content`)、全文和日期 |
| `/atom.xml` | Atom 1.0,同上 |

robots.txt 中会注释注明 llms.txt 地址;页面 `<head>` 带 RSS/Atom 的 `alternate` 链接,可直接接 IFTTT / Zapier / 各类 RSS 自动发帖工具。

## 像素与统计代码

站点设置中的 `meta_pixel_id`、`tiktok_pixel_id`、`custom_head_code`(以及原有的 GA ID):

- 所有页面加载 Meta / TikTok 基础代码并上报 PageView;文章页额外上报 ViewContent;
- 点击 CTA 时上报 Meta `Lead`、TikTok `ClickButton` 和 GA `generate_lead`;
- 像素 ID 保存时校验格式(Meta 为纯数字,TikTok 为大写字母数字),输出时再经 html/template 的 JS 上下文转义;
- `custom_head_code` 原样输出到 `<head>`(只有管理员能填写,最多 20000 字节),可用于百度统计、Clarity、站点验证标签;
- 预览页不加载任何统计代码。

## 蜘蛛与流量统计

中间件异步批量写入 `BotLog`,机器人按名称分为三类(查询时计算,无需迁移):

- **search**:Googlebot、Bingbot、Baiduspider、YandexBot、Sogou、360Spider、YisouSpider 等
- **ai**:GPTBot、OAI-SearchBot、ChatGPT-User、PerplexityBot、ClaudeBot、Google-Extended、Bytespider、PetalBot、Quark(夸克爬虫),以及 Applebot-Extended、Meta-ExternalAgent、Amazonbot、CCBot、DeepSeekBot 等
- **other**:Ahrefs、Semrush 等 SEO 工具

仪表盘展示每日产出、按机器人和"搜索引擎 vs AI 爬虫"的抓取趋势、AI 爬虫明细、今日各类抓取数、被抓取最多的页面。
`/dashboard/overview` 返回 `bot_hits_by_category_today`,`/dashboard/bots` 返回每日 `categories`、`bot_categories` 和 `category_totals`。

## 配置(环境变量,见 `.env.example`)

| 变量 | 说明 |
| --- | --- |
| `APP_ENV` | `dev` / `prod`;prod 下若 `JWT_SECRET` / `ADMIN_PASSWORD` 仍是默认值、`ADMIN_PASSWORD` 少于 12 位、或未设置 `REDIS_ADDR`,会拒绝启动 |
| `APP_ADDR` | 监听地址,默认 `:8080` |
| `DB_DRIVER` / `DB_DSN` | `sqlite`(默认)或 `postgres` |
| `REDIS_ADDR` | 为空则使用进程内队列(仅非 prod);设置后使用 Asynq |
| `EMBED_WORKER` | 在 server 进程内运行任务消费者(默认开) |
| `JWT_SECRET` / `ADMIN_USER` / `ADMIN_PASSWORD` | 后台认证。修改密码或点击"退出"会使已签发的 token 全部失效 |
| `TRUSTED_PROXIES` | 可信反代的 IP/CIDR,只有来自这些地址的 `X-Forwarded-For` 才会被采信(用于登录限流和爬虫日志的客户端 IP)。默认覆盖回环与私网地址 |

**后台会话**:JWT 下发为 HttpOnly cookie(`aiseo_token`, `Path=/api/`, `SameSite=Lax`,HTTPS 时带 `Secure`)。管理端刷新页面会请求 `/api/v1/auth/me` 校验 cookie;脚本/测试仍可用 `Authorization: Bearer`。`/admin` 与 `/api` 带 CSP(`script-src 'self'`,`style-src 'self' 'unsafe-inline'`)。

**登录限流**:同一 IP 15 分钟内失败 10 次,或同一用户名失败 20 次,会被锁定 15 分钟,期间返回 `429` 和 `Retry-After`。计数在进程内存中,多副本部署时每个副本各自计数。

**探针**:`/healthz` 仅表示进程存活(liveness);`/readyz` 检查数据库,以及(若配置了)Redis(readiness,失败返回 503)。
| `LLM_*` | LLM 默认值,后台设置页的值优先 |
| `SCHEDULER_INTERVAL_MINUTES` | 调度器间隔,默认 5 |
| `TEMPLATE_RELOAD` | 模板热加载,非 prod 默认开 |

## 注意事项

- 使用独立的 `cmd/worker`(`make worker`)时,它与 server 不共享进程内缓存,
  站点页面缓存(5 分钟)和 sitemap 缓存(10 分钟)的更新会有这个延迟。
- 关键词状态在需求基础上多了 `drafted`(已生成草稿、未发布)。
- 依赖会把 `go.mod` 升到 `go 1.26`,Dockerfile 已使用对应镜像。
- SQLite 模式限制为单连接(WAL),适合开发和小站点;站群规模请换 Postgres。
- 升级时自动迁移会给 `sites` 增加 `prompt_profile`(默认 `default`)、`target_market`、`cta_*`、`meta_pixel_id`、`tiktok_pixel_id`、`custom_head_code`、`webhook_url`、`webhook_secret`、`auto_social`(默认 false),给 `articles` 增加 `prompt_profile`、`drama_json`、`social_snippets_json`,均可为空或有默认值,旧数据无需处理。
- `Google-Extended` 实际上是 robots.txt 里的授权标记,Google 并不会用这个 UA 抓取,所以这一项通常是 0;Quark 只在 UA 同时含 `bot`/`spider` 时计入,以免把夸克浏览器的真人访问算进去。
- 社媒分发包和 Webhook 走任务队列;使用独立 worker 时,llms.txt / RSS 缓存同样有上面的延迟。

## 开发

```bash
make test    # go test ./...
make vet
make fmt
go test -race -count=1 ./...   # 需要 CGO_ENABLED=1 和 gcc(Windows 可用 MinGW-w64)
```

目录:`cmd/{server,worker}`、`internal/{config,model,middleware,handler/{api,seo},service/{llm,seo_push,scheduler},repository,app,cache}`、`templates/{_shared,default,magazine,cinema-dark,wiki-guide,editorial-minimal,portal-grid}`、`web/`、`automation/n8n/`、`deploy/{caddy,nginx}/`、`docs/`。
新增主题:复制 `templates/default` 为新目录,在站点设置里选择即可;缺失模板会回退到默认主题。
