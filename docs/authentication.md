# 原生认证与权限

浏览器采用NewAPI短期Bearer JWT、HttpOnly刷新Cookie和服务端登录会话。Vue只在内存保存access token，刷新、退出及跨标签页身份变化遵循原生会话合同。数据库会话、账户状态及鉴权版本为授权依据；缓存不能扩大已撤销权限。

| 凭据        | 用途                                                                     |
| ----------- | ------------------------------------------------------------------------ |
| 浏览器会话  | 登录控制台、个人工单、GMPay下单和支付配置                                |
| 原生管理PAT | `user_access_tokens`、`nap_`凭据；按scope与当前用户角色/资源权限交集执行 |
| API Key     | 模型中继、模型限制、按 Key 的渠道路由、额度和IP限制；不能代替管理会话    |

PAT管理使用 `/api/user/access_tokens`、`/catalog`、`/scopes`，创建、变更scope和撤销按原生安全验证绑定执行。明文只在创建时返回；后端存储摘要和授权信息。不存在旧 `personal_access_tokens` / `pat_` 产品或 `/api/next` 管理层。具体字段以 `controller/access_token.go`、`service/access_token_scope.go` 为准。

每个管理路由在原生scope注册表中明确声明，未声明PAT不放行。工单管理新增 `ticket:read/reply/manage`，Token私有路由新增 `routing:read/write`；二者都注册到同一authz模型。个人工单与GMPay下单session-only，即使PAT携带wallet或ticket权限也拒绝。

刷新和退出分别为 `POST /api/user/auth/refresh`、`POST /api/user/auth/logout`。会话查询与撤销使用 `/api/user/sessions`。Secure Cookie模式要求精确HTTPS Origin，可信URL不是CORS白名单。公开部署设置稳定 `SESSION_SECRET`、`CRYPTO_SECRET`、`SESSION_COOKIE_SECURE=true` 与精确 `SESSION_COOKIE_TRUSTED_URL`；本地候选HTTP配置不得复制到公网。

Vue沿用上游会话提示：后端随Refresh Cookie写入非HttpOnly的 `new_api_has_session=1`（`service/auth_session.go`）。首页、登录注册页和公开模块在内存无会话且无提示Cookie时直接按访客渲染，不请求refresh，避免匿名访问消耗按IP计数的CriticalRateLimit；refresh遇到429、5xx或网络错误时这些页面降级为访客视图，响应格式错误（`INVALID_RESPONSE`）和其他状态照常报错。requiresAuth页面不以提示Cookie判定登出，总是向服务端确认，失败时显示对应错误页（`frontend/src/stores/auth.ts` 的 `ensureVisitorSession` / `ensureSession`）。

`TRUSTED_PROXIES` 仅声明实际反向代理，不能信任客户端提供的任意转发头。API与模型请求限流沿用原生middleware及Redis/内存行为；不再声明旧“每逻辑请求成功名额持久租约”和独立准入合同。当前产品仅单节点，认证子系统的缓存能力不授予扩容授权。

注册验证码 `GET /api/verification` 和找回密码 `GET /api/reset_password` 分别受密码注册与邮箱验证开关、密码登录开关约束。两个入口都禁用缓存并限制发送频率，启用 Turnstile 时每次请求单独验证。通过格式和策略校验后统一提示已提交，后台核对账户与投递条件，响应不透露邮箱是否存在，也不承诺已送达。找回邮件只发往匹配的已存邮箱。

注册在用户名检查后、插入用户前原子消费验证码，仅绑定验证通过的邮箱。重置密码的 `POST /api/user/reset` 同样禁止缓存，令牌只能消费一次。

站点OAuth、Passkey、两步验证和密码加密继续采用NewAPI。OAuth 登录 flow 另绑定发起浏览器：`ren2hub_oauth_` 加 state 的 SHA-256 前 24 个十六进制字符为 Cookie 名，随机值不进入 JSON 响应；HttpOnly、SameSite=Lax、Path=`/api/oauth/`，Secure 沿站点配置，有效期 10 分钟。浏览器绑定缺失或 Cookie 错配时，在换码前返回 403，并带 `code: "OAUTH_FLOW_BROWSER_MISMATCH"`，不消费 flow、不创建会话。无效或过期 state、已消费 flow、绑定或验证身份时的会话不匹配等其他 403 保留各自原有响应，不使用这个 code；成功消费或提供商取消后只删除对应 Cookie，临时换码失败保留重试。绑定和验证身份沿既有会话授权。旧 Codex/type 57 专用渠道退役不等于删除站点OAuth登录。权限菜单由后端能力/权限投影控制，最终授权始终在服务端完成。

提供商插件登录使用原生 AuthFlow、用户/会话/flow 绑定与 CAS；它与站点 OAuth 分开。凭据摘要接口需要渠道读取权限，登录和继续操作需要渠道敏感写权限，秘密不进入摘要响应。

管理员发布用户协议或隐私政策后，登录和注册页显示勾选项及文档链接，未勾选时密码登录、Passkey 主登录、OAuth 登录与注册都被前端阻止；两步验证里的 Passkey 属于已同意的同一次登录。没有发布文档时不显示。服务端没有对应校验，与上游相同。

微信验证码登录的 `GET /api/oauth/wechat` 在消费验证码和建立会话前检查 `Sec-Fetch-Site`：头存在时只允许 `same-origin`，其它值返回 403；不带该头的非浏览器请求保留既有行为。通用 OAuth GET 回调由每个登录 flow 的浏览器 Cookie 绑定保护；退役 Telegram GET 登录返回 410。
