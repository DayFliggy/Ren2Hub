# 钱包、定价与充值 API

管理接口通常返回 `{success,data,message?}`；原生金额及下单接口可能使用 `{message:"success",data,...}`。客户端必须按各接口合同检查业务成功，不能只看 HTTP 200。quota 使用原生 JSON number，时间与 ID 使用原生字段，不能发送旧账户版本或资金事件指纹。

| 接口                                                               | 用途                                                                                                                                                                         |
| ------------------------------------------------------------------ | ---------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| `GET /api/user/self`                                               | 当前用户 `quota`、`used_quota`、权限与设置                                                                                                                                   |
| `GET/POST /api/token/`、`PUT /api/token/`                          | API Key 原生预算、模型及 IP 限制；路由由 `/routing` 子接口管理                                                                                                               |
| `GET /api/user/topup/info`                                         | 当前启用支付方式和最低金额；含 GMPay 开关及资产                                                                                                                              |
| `POST /api/user/amount`                                            | 原生充值金额计算，结果为格式化金额字符串                                                                                                                                     |
| `GET /api/user/topup/self`                                         | 本人原生充值记录；`start_time` 早于 30 天截止点时截到截止点                                                                                                                  |
| `GET /api/user/topup`、`POST /api/user/topup/complete`             | 管理员查询与人工补单                                                                                                                                                         |
| `GET /api/user/topup/stats`                                        | 管理员，PAT 需要 `billing:read`；按币种、日期和 `methods[]`（支付方式×币种）汇总，不跨币种合并                                                                               |
| `GET /api/user/topup/ranking`                                      | 管理员，PAT 需要 `billing:read`；只统计成功订单，按到账额度降序、同额按 `user_id` 升序，`limit` 取 1–50、默认 10；不返回支付凭据                                             |
| `GET /api/user/affiliate`、`GET /api/user/affiliate/invitees`      | 返利余额、规则及脱敏邀请名单                                                                                                                                                 |
| `GET /api/user/affiliate/records`                                  | 本人的原始返利记录；包含 `invitee_id`、`source_id` 和 `base_quota`，不属于脱敏邀请名单                                                                                       |
| `POST /api/user/affiliate/transfer`、`POST /api/user/aff_transfer` | 带 `operation_id` 的全额幂等转入；拒绝旧金额参数。两条路由都只接受浏览器会话，PAT（含 legacy PAT）返回 403 `AUTH_SESSION_REQUIRED`                                           |
| `GET /api/user/topup/admin/detail/:trade_no`                       | 管理员订单详情；`affiliate` 为订单发出的返利 `{inviter_id, reward_quota, reversed}`，没有发出返利时为 `null`。本人的订单详情 `/api/user/topup/detail/:trade_no` 没有这个字段 |
| `POST /api/user/topup/admin/affiliate-reversal`                    | 管理员按订单回收返利，见下文“回收返利”；PAT 需要 `billing:write`                                                                                                             |
| `GET /api/pricing`                                                 | 原生模型价格投影                                                                                                                                                             |
| `GET/PATCH/POST /api/option/model_pricing`                              | 模型配置读取、版本校验保存                                                                                                                                                   |
| `POST /api/option/model_pricing/{preview,convert}`                 | 草稿辅助操作，不创建请求预留                                                                                                                                                 |
| `GET /api/log/self`、`GET /api/log/`                               | 用户与管理员用量日志                                                                                                                                                         |

`GET /api/pricing` 按可用渠道返回价格。多服务方模型的 `ordinary_pricing` 表示还有普通请求价格，`price_unavailable` 表示当前范围缺少可用价格，不能按免费展示。管理端定价预览用 `ordinary_channel_ids` 和插件项的 `channel_ids` 标明可用渠道。实际结算以所选渠道及服务方为准，渠道倍率只乘一次。历史任务用量只匹配对应插件的单位，找不到时不借用其他插件的单位，不重算原扣款。

管理员可在[计费表达式](../../pkg/billingexpr/expr.md)中使用 `holiday("CN")`。Go 与 Vue 按北京时间读取同一份离线日历，仅公布的放假日返回真。未覆盖年份返回假，周末规则需单独配置。系统不预设模型价格或表达式。

渠道的 `setting.no_charge_empty_failure` 默认关闭。Chat、Messages、Responses 和 Gemini 生成失败或中断，且没有可计费输出时，开启此项会按零结算并退还预扣。正常空结束、客户端主动断开、业务拒绝或已有输出不自动免扣。默认按实际用量和定价结算。日志 `other.empty_failure` 表示判定结果，实际扣费以记录金额为准。已交付输出后不因末帧异常重放请求。

OpenAI 网页搜索按请求路径计次。直连 Responses 时，供应商上报的有效 `tool_usage.web_search.num_requests` 覆盖输出项计数，零次也生效。缺少有效次数时沿用上游的动作与状态过滤。

Chat、Claude Messages 经 OpenAI 适配器转 Responses 时，保留上游按 `web_search_call` 输出项计费的规则和原有计价键。供应商上报的非负整数高于已计次数时，只补足差额。已计次数包含同一计价键下 `search-preview` 模型自带的一次搜索。缺失、无效、相等或较低的次数均不改变费用。因此有一个输出项时，即使供应商上报零次或动作是 `open_page`，转换路径仍可能收取一次搜索费。

钱包与令牌同事务结算。提交回执不明时不自动重试，管理员可通过 `settlement_failure` 中的预扣额、应扣额和 `commit_unknown` 核对。Realtime 会话结算扣除逐轮已收额度。

启用余额提醒后，结算使用当前钱包余额判断，未开启 Redis 时计入尚未落库的批次变更。低于个人阈值或站点默认值时尝试取得发送标记，余额恢复到阈值后清除标记。Redis 标记有效期为 30 天，无 Redis 时标记仅在本进程有效。投递返回错误时尝试清除标记，通知限流除外。缺少收件地址时跳过投递并保留标记。

订单查询的 `keyword` 使用原生 `sanitizeLikePattern`：不带 `%` 时按订单号精确匹配；最多两个 `%`，不允许 `%%`。列表与统计共用同一套筛选；列表只在 `keyword` 非空时沿用原生的 `COUNT` 查询上限参数 10000，空关键词不设置该参数，不能视为所有查询的结果数量或扫描成本上限。管理员统计仍读取全部匹配记录。30 天截止点只作用于本人查询 `/api/user/topup/self`；管理员列表、`stats` 和 `ranking`（包括带 `user_id` 的查询）与上游 `GetAllTopUps` 一致，未传 `start_time` 时不设下限。`stats` 和 `ranking` 接受与列表相同的 `start_time`、`end_time`、`user_id`、`keyword`、`method`、`currency`。`method` 按有效支付方式筛选：`payment_provider` 非空时取它，否则取 `payment_method`；不属于 `epay`、`gmpay`、`stripe`、`creem`、`waffo`、`waffo_pancake`、`balance` 的归为 `other`，`methods[]` 按同一规则分组。没有 provider 的遗留订单不按 `payment_method` 推断渠道。`method` 只接受上述值和 `other`，其余返回错误。

`stats` 的 `daily`、`GET /api/user/affiliate` 的 `monthly_series` 和 `GET /api/data/self/summary` 的日界按 `tz_offset` 划分。参数沿用浏览器 `Date.getTimezoneOffset()` 约定：分钟数，UTC 以西为正，取值 -840 到 840；未传时按 UTC。非整数或超出范围返回 400 和 `message_key: "Invalid timezone offset"`，返利接口在解冻前拒绝。偏移在整个窗口内固定，窗口跨越夏令时切换时，切换后的日期或月份边界按切换前的偏移计算。

TOKENS 模式下按整数额度输入，允许非整充值单位。易支付、GMPay 和 Stripe 的最低输入按配置单位换算，Waffo 与 Pancake 直接使用接口下限。易支付、Waffo 和 Pancake 的报价与下单都要求舍入前金额至少为 0.01，按币种精度舍入后必须大于零。GMPay 要求舍入后实付大于 0.01 元，调用共用报价接口时传入对应的 `payment_method`。非整单位订单的旧整数字段 `Amount` 记为 0，避免按截断的购买数量入账。报价和下单共用本金，冻结的 `ExpectedQuota` 包含加赠，返利只按本金计算。Stripe 的 `Money` 保留购买数量，实付按 `PayAmount` 与币种显示。非整单位订单按配置 Price 核对产品和单价，用行项目总额创建 Checkout。税前小计不符则拒绝下单，并尝试关闭仍开放的会话。历史无快照订单按提供商语义恢复本金，Creem 数量已是额度。

支付回调和人工补单通过订单行锁、状态校验与事务保证最多入账一次。Epay、GMPay、Stripe、Creem、Waffo 和 Waffo Pancake 的支付回调均向统一结算传入 `TopUpReceipt`，按精确十进制值核对冻结的 `PayAmount` 和 `Currency`。冻结值缺失或不符时不入账，也不改变订单状态。人工补单仍是管理员操作，不伪造供应商回执。GMPay 的 CNY 币种来自订单与本地合同，回调没有独立的法币或网络字段。

| 渠道          | 成功回执与冻结金额核验                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                  | 官方来源                                                                                                                                                                                                                                                                                                                         |
| ------------- | --------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- | -------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| Stripe        | `checkout.session.completed` 或 `checkout.session.async_payment_succeeded` 且 `payment_status=paid`。`amount_subtotal` 是折扣与税前的最小货币单位，经建单使用的同一函数换算；有 `currency_conversion` 时使用其中的 `amount_subtotal` 与 `source_currency`。不以 `amount_total` 拒绝合法优惠码、税费或本地币种展示。completed 的 unpaid 是正常中间态，保持待处理且不记拒绝审计，等待 async paid 入账；no_payment_required 仍不入账并记拒绝审计。                                                                                         | [Checkout Session](https://docs.stripe.com/api/checkout/sessions/object)、[履约](https://docs.stripe.com/checkout/fulfillment)、[货币单位](https://docs.stripe.com/currencies)、[Adaptive Pricing 字段变更](https://docs.stripe.com/changelog/basil/2025-03-31/add_presentment_details)                                          |
| Creem         | `checkout.completed`、`object.status=completed`、`object.order.status=paid`，`request_id` 对应本地订单。按 `order.amount`（分）及 `order.currency` 核验；`amount_paid`、`amount_due` 含税，不能替代折扣税前金额。建单省略 `units`，官方默认一件；回执存在 `units` 时必须为 1。                                                                                                                                                                                                                                                          | [Webhook 字段与含税示例](https://docs.creem.io/code/webhooks)、[OpenAPI](https://docs.creem.io/api-reference/openapi.json)                                                                                                                                                                                                       |
| Waffo         | 仅 `PAY_SUCCESS` 入账，核对 `orderAmount`（主单位）与 `orderCurrency`；报文出现非 null 的 `originalAmount` 则拒绝折扣订单，JSON `null` 视为缺失。`finalDealAmount` 和 `userCurrency` 可能包含换汇或付款方费用，不参与冻结价核验。`merchantInfo.merchantId` 存在时必须匹配配置；缺少 `merchantInfo` 时用本商户凭据查 `paymentRequestId`，复核订单号、终态、金额及币种。                                                                                                                                                                  | [金额与币种](https://waffo.com/docs/en/support/order-amount-and-currency-fields-faq)、[通知字段](https://waffo.com/docs/en/support/webhook-payload-field-faq)、[订单查询](https://waffo.com/docs/api-reference/收单商户api接口/order-inquiry)、[错误分类](https://waffo.com/docs/en/developer-docs/core-concepts/error-handling) |
| Waffo Pancake | 保留 `mode` 与回调路径环境一致的要求，另要求 `storeId` 匹配配置；平台验签公钥跨店共用，验签本身不能证明店铺归属。`order.completed` 还要求 `orderStatus=completed`，`paymentStatus` 存在时为 `succeeded`。有 `listPrice` 时核对 `subtotal` 与冻结金额；`discountAmount` 存在时须为 0，不存在时须有 `taxAmount`，并满足 `subtotal + taxAmount = total`。`listTotal`、`chargedAmount` 存在时各自须等于 `listPrice.total`。无 `listPrice` 的旧报文核对 `amount`，并要求 `taxAmount=0`。币种使用回执的定价币种，保留订单号与购买者身份核验。 | [Webhook 合同](https://docs.waffo.ai/api-reference/webhooks)、[本地币种定价与报表](https://docs.waffo.ai/features/local-currency)                                                                                                                                                                                                |

Creem 商品配置是入账核验依据：本地商品 JSON 的 `price`、`currency` 必须与 Creem 后台对应 `product_id` 的价格、币种逐分一致。配置不一致时，即使用户已按 Creem 后台价格付款，回执仍按永久不符处理：返回 200、不入账并记录 `payment.callback_rejected` 审计；需核对配置与付款后按人工补单流程处理。保存配置或建单不会在线查询商品价格。

上述四个渠道对已验签的永久核验不符返回 2xx，不入账并记录 `payment.callback_rejected` 安全审计及告警日志；审计仅保留渠道、订单号与拒绝原因，不保存支付报文、签名或凭据。Waffo 缺商户字段时的查单返回 `A0009` 按永久不符处理；`E0001`、C 类错误、SDK 网络/响应验签/解析错误及未识别错误均不入账，返回 503 与签名 `failed` 响应以便重试。Stripe、Creem、Waffo、Pancake 结算事务的临时失败返回 500，重试可完成仍待处理的订单。

Stripe 新订单号为 `stripe_` 加服务端创建的 Checkout Session ID 的 SHA-256 前 16 字节的十六进制编码。回调验签后只按会话 ID 定位订单，忽略 `client_reference_id`，不记录签名和报文。历史 `ref_` 待支付订单无法由新规则自动匹配。升级前应核对在途订单并等待结算，遗留订单须核对支付凭证和入账状态后再处理，不重算历史额度。

Pancake 已验签支付事件遇到临时查单错误时返回 503，无法解析的订单仍返回 200。SDK 的五分钟验签时间窗保留。Waffo 非 `PAY_SUCCESS` 通知仍可能将待支付订单置为失败。不能因 HTTP 200 推断已经入账。未经验证的签名不会进入可信拒绝审计。Epay 验签或入账失败返回 `fail`；GMPay 请求格式错误返回 400 `fail`，验签或结算失败返回 200 `fail`，只有成功返回 200 `success`，两者没有本批四渠道的永久错误 ACK 分类。GMPay 的有限重试及旧订单处理见 [GMPAY.md](GMPAY.md)。

注册时传入邀请码，就必须成功归因；无效邀请码、邀请人停用或邀请码停用会使整笔注册回滚。返利活动关闭时，任何携带邀请码的注册都会返回 `AFFILIATE_DISABLED`，默认配置也关闭活动；此时需要移除邀请码或由 Root 开启活动。该规则同样作用于密码、OAuth 和微信注册，没有恢复上游忽略无效邀请码的行为。

“脱敏”仅指邀请名单的显示字段。返利记录接口和 `/api/user/affiliate` 的 `records` 继续返回原始 `invitee_id`、`source_id` 和 `base_quota`；充值来源的 `source_id` 是充值记录 ID，管理员加额来源是操作标识，并非统一的商户订单号。现有接口允许邀请人看到这些来源标识及额度基数，本轮保留该响应形状，不宣称返利记录已匿名化。

每个受邀人的返利上限按历史 `accrue` 毛额累计，冲回不释放上限；邀请名单的奖励显示也是毛额。名单排除软删除用户，而累计邀请人数和月度序列包含软删除记录，软删除后两种人数可能不同。这些是现有统计与返利口径，不改变充值到账额度。

充值订单的返利在拒付（付款成功后被银行或支付平台撤回）或退款后不自动回收。管理员在订单详情执行“回收返利”（`POST /api/user/topup/admin/affiliate-reversal`，请求体只接受 `{"trade_no":"..."}` 一个 JSON 对象，未知字段或多余内容被拒），每个订单只回收一次，按回收时的状态处理这笔返利：

- 仍在冻结：从邀请人的冻结返利扣回，到期后不再解冻出这笔额度。
- 已解冻：先解冻其他到期的返利，再从未归因的可用返利扣回。充值返利不记划转归因，扣不到的部分（已划转到钱包）记为欠款 `aff_offset_debt_quota`，由以后的返利先行抵扣。
- 这笔返利当初抵掉的旧欠款重新记为欠款。

仍归因到管理员加额的返利不动，它随扣减受邀人额度冲回。回收不改变累计返利、每个受邀人的上限（按毛额累计，回收不释放）、受邀人的钱包和订单状态；受邀人的额度由管理员另行扣减。成功返回 `record`（`kind` 为 `reversal`、`source_type` 为 `topup_reversal` 的返利记录，`credited_quota` 为扣回的额度，`debt_added_quota` 为新增欠款，字段含义与管理员加额冲回的记录相同）、`replayed`、`reversed_quota`（这笔返利的毛额）、`revoked_quota`（扣回的额度）、`debt_added_quota`。再次回收同一订单返回原记录、`replayed: true`，不再改动余额。订单不存在返回 `Top-up order does not exist`；订单未付款、没有邀请人、返利被跳过或邀请人已不存在返回 `this order has no referral reward to reverse`；管理员不能回收同级或更高角色邀请人的返利，Root 不受此限；已软删除的邀请人仍可回收。首次成功写一条审计 `topup.affiliate_reverse`，重放不再写。回收不受返利活动开关和支付合规确认影响。

回收记录出现在管理员和本人的返利记录里，可按 `kind=reversal` 筛选；回收也不改变邀请名单的奖励显示和月度序列。除按订单回收和随扣减受邀人额度冲回管理员加额的返利外，没有其他扣减邀请人返利的接口。

模型、充值与管理员操作仍须满足原生角色、scope、业务校验及适用的安全验证。GMPay 与个人工单额外限定浏览器会话；管理员工单使用原生 ticket scopes，见[扩展接口](../routing/GATEWAY_API.md)。

旧 `/api/next`、`/api/billing/self/reservations`、`/api/billing/self/events` 与独立网关账务指标不是现行 API。不能根据历史 OpenAPI 文件恢复这些端点。金额计算见[定价](PRICING.md)，GMPay 响应例外和回调见[支付合同](GMPAY.md)。
