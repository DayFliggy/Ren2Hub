# 充值加赠

充值加赠不改变实付金额，而是按本金额外入账一笔加赠额度。加赠比例由四部分相加后封顶：单笔入账阶梯、固定加赠、全站阶梯，以及个人日/周/月阶梯中最高的一项。适用范围是全部六个在线充值渠道（易支付、GMPay、Waffo、Waffo Pancake、Stripe、Creem）、兑换码和管理员加额，每笔入账只决定一次。模型调用按上游 NewAPI 计价（模型价 × 渠道倍率）。加赠不附带会员权益，也不建资金账务；扣费、退款和结算仍走原生钱包与 BillingSession。

管理入口为「系统设置 → 计费 → 充值加赠」`/system-settings/billing/topup-bonus`，仅 Root 可访问。编辑器依次是固定加赠与上限、单笔入账阶梯、全站阶梯和个人日/周/月窗口。切换窗口时整份草稿保留；未选中窗口里的错误同样阻止保存，并在页签上标出。排除账号和加赠估算默认收起。所有表的模式和档位作为一个版本一次保存。

## 公式

```text
r_amount = 单笔入账阶梯中阈值不大于本笔本金的最高一档
r_user   = max(r_day, r_week, r_month)
r_total  = min(r_amount + r_fixed + r_site + r_user, cap)
加赠     = floor(本金 × r_total)
到账     = 本金 + 加赠
```

每张表取阈值不大于金额的最高一档。空表或 mode=off 的表贡献 0，shadow 只记录、不生效。cap 不超过 50%，所以加赠总小于本金。各来源的本金如下：

- 易支付、GMPay、Waffo、Pancake：服务端 `validateTopUpQuota` 的结果。
- Stripe：`getStripeCreditedQuota` 的结果。
- Creem：商品配置的 quota。
- 兑换码：码面额度。
- 管理员加额：输入的额度。

实付仍按各渠道的原生公式计算，并去掉上游 `AmountDiscount`；`RoundTopUpPay` 是唯一的舍入点。

| 情形                                 | 处理                                                                                                               |
| ------------------------------------ | ------------------------------------------------------------------------------------------------------------------ |
| 六个在线充值渠道                     | 下单时决定加赠并冻结在订单上，回调和管理员补单只按冻结值入账                                                       |
| 兑换码                               | 在兑换事务内、码状态 CAS 成功之后决定，加赠写入兑换码的 `bonus_quota`                                              |
| 管理员加额                           | 在操作号重放与冲突检查之后决定，写入 `admin_quota_operations.bonus_quota`；减额和覆盖不加赠                        |
| 签到、注册与邀请奖励、返利划转、退款 | 不加赠                                                                                                             |
| 排除名单内的用户                     | 不计入全站总额，没有全站和个人加赠，固定加赠和单笔阶梯照常，不查询小时表                                           |
| 窗口数据不完整                       | 暂停个人和全站加赠，固定与单笔阶梯照常，模型扣费继续                                                               |
| 加赠配置无法读取                     | 在线充值返回 `code=topup_bonus_unavailable` 且不建单，兑换和管理员加额也不入账                                     |
| 返利基数                             | 本金；加赠不产生返利                                                                                               |
| 并发或囤积                           | 在线充值按下单时、兑换和管理员加额按入账时的窗口定档；多笔并发可以拿到同一档，不设累计额度；退款不追溯已发放的加赠 |

加赠决策只读取请求开始前预载的窗口与配置，事务内不再查询；模型层在重放检查或兑换 CAS 之后才调用它，所以重放、冲突和已用兑换码都不会重新决定加赠。

## 在线充值的报价与确认

易支付、GMPay、Waffo 和 Pancake 的 `.../amount` 接口仍在 `data` 中返回实付字符串，实付不受加赠影响。顶层另有 `quote` 对象，字段如下：

- 额度：`principal_quota`、`bonus_quota`、`expected_quota`。
- 价格：`currency`、`pay_amount`。
- 比例：`applied_rate`、`amount_rate`、`fixed_rate`、`site_rate`、`personal_rate`。
- 封顶与窗口：`cap_applied`、`window_status`、`window_reason`，以及可选的 `winner_window`。

它们的 pay 请求可带 `expected_pay_amount` 与 `expected_currency`：两者同时出现或同时缺失，只给一个时返回参数错误。另可带独立的 `expected_bonus_quota`。三者全缺时不做比较，用于兼容上游客户端。`expected_bonus_quota` 必须是 JSON 整数，`null`、字符串、负数、小数、指数形式和超过钱包上限的值都按参数错误处理。价格或加赠任一不一致，返回 `{"message":"error","code":"topup_quote_changed","data":"<文本>","quote":{...}}`。

Stripe 和 Creem 的实扣由远端价格决定。前端先用 `GET /api/user/topup-bonus/preview?principal_quota=` 取得加赠，下单时只带 `expected_bonus_quota`。加赠不一致时返回 `code=topup_bonus_changed`，并在 `bonus` 字段中附上新的加赠视图（不含价格）。所有确认检查都在写本地订单、创建 Checkout Session 或调用网关之前完成，因此不会留下订单。本站前端总是携带确认字段，收到变化后展示新的报价或加赠，等用户再次确认。

订单把全部到账额度冻结在 `TopUp.ExpectedQuota`（本金 + 加赠），`BonusQuota` 记录其中的加赠，`AffiliateBaseQuota` 等于本金。结算只读取这些冻结值，最多入账一次，回调不会重新计价。不认识 `BonusQuota` 的旧版本同样按 `ExpectedQuota` 入账，并按 `AffiliateBaseQuota` 计算返利，所以回滚后加赠照常发放、只发一次。Stripe 的 `Money` 仍保持原生数量含义。

## 决策记录与展示

扩展表 `topup_bonus_decisions` 以 (source_type, source_id) 为主键，保存用户、配置版本和完整决策 JSON。source_type 取 `topup`、`redemption` 或 `admin_quota`。在线充值的决策记录随订单在下单事务中写入，未付款的订单也有记录；兑换和管理员加额的决策记录与入账写在同一事务里。所以决策记录不是入账凭证。inactive 决策不写记录，shadow 和 `shadow_unavailable` 照常写入。它只用于解释，结算、回调和估算都不读取。完整决策只出现在管理员订单详情 `GET /api/user/topup/admin/detail/:trade_no` 的 `bonus` 字段中。用户和管理员的订单列表只带 `bonus_quota`。

各入口的展示：

- 兑换接口：`data` 为到账合计，顶层 `bonus_quota` 为其中的加赠；有加赠时，充值日志写明加赠额度。
- 管理员加额：响应的 `data.bonus_quota` 是加赠额度，重放时返回已提交的值。收款人的充值日志追加 ", including a bonus of N"，审计参数带 `bonus_quota`；`quota` 仍是输入的本金。
- 已使用的兑换码不可修改，状态只能在启用和禁用之间切换，因此已发放加赠的来源记录保持不变。

## 窗口

小时表 `topup_bonus_usage_hourly` 按 (user_id, 整点 UTC) 记录同步计费路径的用量。是否计入取决于计费路径，不取决于模型、是否流式或客户端是否等待结果：

同步结算的文本、音频、实时请求和违规费计入。视频、Suno、Midjourney 和任务插件的提交、补扣、退费均排除，包括当场交付结果的图片任务。原生 `used_quota` 仍包含任务消费，不能用来补算历史小时。升级保留已有小时行作为基线。

`sync_usage_receipts` 保存请求标识、费用类型、预扣目标、实时分段序号、净额和结算状态。预扣、补扣、退款和差额结算先协调同一用户与令牌的存量队列，再在主库事务中写钱包、令牌和凭据。即使启用批量更新，同步扣费也直接落库，提交后刷新或失效对应缓存。普通用量与违规费独立去重。零差额和全额退款保留最终净额，净额为零不增加小时用量。明确回滚时保留实际预扣，显式重试只补差额。

最终用量先写 `topup_bonus_usage_events`，失败时用保存点回滚该语句，改写 `wallet_usage_recoveries`。两者都不可用时由主库凭据补发。若凭据写入失败但已保存终态，按结算标识从事件和恢复记录核对重复提交，冲突时拒绝资金变更。凭据也无法写入时，钱包行用内部只读字段保留最近 91 天的缺口小时，迁移前记录的缺口仍参与检查。钱包事务本身失败按结算错误处理。提交回执丢失时优先读取同标识的终态，不能证实的用量进入核对，不自动重放资金操作。进程重启后，前一租约留下的未关闭预扣待核对，只有已确认且无未结预扣的实时扣款可以自动恢复。

系统任务 `topup_bonus_usage` 的调度间隔为 15 秒，每批最多处理 256 条。它恢复补记记录，将 `ready` 事件按用户和 UTC 小时合并，在同一事务内累加小时表、更新进度并把事件转为 `applied`。失败回滚整批，重启后继续。业务日 D 的截止点是配置时区的当天 00:00。日、周、月分别取截止点前 1、7、30 个完整业务日，左闭右开。正常排队的当日事件不影响已结束的窗口。迟到写入汇总后立即失效旧日缓存，后续报价使用补齐的数据，已冻结订单保持原值。

个人净额为负时按 0 计。全站总额是排除名单以外各用户月窗口金额之和，负值同样按 0 计。

只按 `on` 且存在阶梯的最长窗口检查 `[start, cutoff)`。全站使用 30 个完整业务日。今天和区间外的积压不影响发放。区间内有待恢复记录、缺口或未决结算时，个人和全站分量同时暂停，固定与单笔阶梯照常。排除账号不读取窗口，shadow 失败不阻断启用分量。

个人用量按用户缓存，全站总额按配置版本缓存。报价的完整性检查和窗口查询共享 3 秒预算，读取前后核对汇总版本，变化时重试一次。全站查询失败后退避 10 秒。独立任务 `topup_bonus_cleanup` 每小时分批清理 90 天以前的小时行、已完成事件和已交接凭据，失败后重试，未决记录与人工核定审计保留。

## 配置

配置存于追加表 `topup_bonus_configs`（schema_version 1），每次保存插入一个新版本，不写 `options` 表。表为空时使用内置版本 0：

- 上限 5%，固定加赠 0。
- 单笔阶梯与全站阶梯为 off 且没有档位，个人三表为 shadow。
- 排除用户 1。

服务在提供服务前加载配置，读取失败则启动失败；加载成功后快照保留在内存中。只有 `PATCH /api/option/topup_bonus` 能写入配置，请求须带 `expected_version`，与当前版本不一致时返回 409。直接改库要重启才生效。配置快照、保存互斥和日缓存都在进程内，所以只支持单实例部署。

校验规则：

- 请求体不超过 64 KiB，超出返回 413。
- 严格 JSON，未知字段一律拒绝。
- 比例和阈值必须是字符串，给 JSON 数字时拒绝；`schema_version` 是整数，`excluded_user_ids` 是整数数组。
- 比例为最多 4 位小数的十进制字符串。cap 不超过 0.5，其他比例不超过 cap。
- 每表最多 10 档，阈值为 quota 整数字符串，严格递增，比例不递减。
- 时区在未来 366 天内都必须是整小时偏移。
- 排除用户最多 100 个，不重复。

## 从充值折扣迁移

加赠替换了 2026-11-10 的充值折扣，旧配置和旧表不保留。AutoMigrate 先给 `top_ups`、`admin_quota_operations`、`redemptions` 增加默认值为 0 的 `bonus_quota` 列，旧行不加赠。随后首次启动依次执行：

1. 加赠配置表为空时，把最新一版折扣配置原样复制为加赠版本 1，作者和时间不变；比例数值沿用、不做等值换算，5% 折扣即变为 5% 加赠。复制后的配置须通过校验、加载成功，才删除 `topup_discount_configs`。加赠表已有版本时以它为准，只删除旧表。
2. 小时用量按 1000 行一批移入 `topup_bonus_usage_hourly`。每批在一个事务里逐行相加，再按主键删除源行，删除行数必须为 1；全部移完后删除源表。中断后重启会从剩余行继续，不会重复计数。
3. 删除 `topup_discounts`、`usage_discount_configs`、`usage_discount_hourly`。

任一步失败都会停止启动，查询旧表是否存在失败也一样。迁移没有总事务：失败时只回滚当前批次，已完成的配置复制、旧配置表删除和已提交的小时批次保留，重启后从剩余数据继续。所以中途失败后的数据库已部分迁移，不能把它当作原状直接切回旧镜像。回滚到折扣版本时，旧镜像会重建空的折扣表并使用内置默认配置（无折扣）。已建的加赠订单仍按冻结的 `ExpectedQuota` 足额入账。旧版没有兑换码不可变限制，回滚期间已用兑换码可以被改动。再次升级时，回滚期写入的小时用量会相加迁入。

## 接口

| 方法与路径                              | 权限 | 作用                                                                                                                        |
| --------------------------------------- | ---- | --------------------------------------------------------------------------------------------------------------------------- |
| `GET /api/option/topup_bonus`           | Root | 当前配置与版本                                                                                                              |
| `PATCH /api/option/topup_bonus`         | Root | 保存新版本                                                                                                                  |
| `GET /api/option/topup_bonus/status`    | Root | 业务日、截止点、全站月额与当前档、健康计数、汇总进度及失败信息                                                                                  |
| `GET /api/option/topup_bonus/reconciliation` | Root 登录会话 | 按 `state`、`start` 和 `end` 过滤，UTC 秒左闭右开，`page` 从 1 开始，`page_size` 最大 100 |
| `POST /api/option/topup_bonus/reconciliation/:id/resolve` | Root 登录会话 | 提交 `expected_version`、非负整数 `quota` 和必填 `evidence`，核定待确认用量 |
| `POST /api/option/topup_bonus/estimate` | Root | 用草稿回放最近 30 个完整业务日的全部入账，结果是估算                                                                        |
| `GET /api/user/topup-bonus`             | 本人 | 下一笔入账除单笔阶梯外的加赠比例（零阈值档也只列出、不计入）、启用的单笔阶梯档位和个人窗口；不含全站金额、排除名单和 shadow |
| `GET /api/user/topup-bonus/preview`     | 本人 | `principal_quota` 一笔入账的加赠视图，供 Stripe 与 Creem 下单前确认；Access Token 需要 `wallet:read`                        |

报价、本人视图、预览和 Root 状态共享 `window_status` 与 `window_reason`。正常或不依赖窗口时为 `ok` 和空字符串。`incomplete` 暂停两个窗口分量，原因取 `pending`（跨日积压或汇总失败）、`settlement_unknown`（结算待核对）、`storage_error`（存储故障或缺口）、`query_error`（小时查询失败）。Root 通过 `metrics_available` 判断指标是否可读，读取失败显示未知，`last_metrics_at` 表示本进程最近一次成功读取的时间。`pending_events` 含全部积压及缺口，`affected_events` 只计启用区间内的条目。另见 `last_aggregated_at`、`last_failure_at` 与 `last_failure`。时间为 Unix 秒，未发生时为 0。仅完整时使用全站金额和档位。

只有 `unknown` 逐笔记录可核定。活跃请求、待恢复、已完成和缺少逐笔凭据的纯时间缺口不能改写。重复提交相同核定结果和依据返回原审计，冲突返回 409。核定与原状态、原用量、操作人、时间和依据同事务保存，仅调整加赠统计，不修改钱包、令牌或已冻结订单。用户界面只提示窗口暂停和仍然有效的分量。

估算回放三类来源，均按配置时区的本地午夜划分业务日，夏令时的 23 或 25 小时日同样按日界划分：

- 六个在线渠道的成功订单，按 `create_time` 归日，本金为 `ExpectedQuota − BonusQuota`。
- 已使用的兑换码，包括使用后被删除的，按 `redeemed_time` 归日。
- 管理员加额，按 `created_at` 归日，含旧版空 mode 的加额。

每笔用归日当天的窗口和本笔本金定档（在线订单即下单日），加赠单独向下取整。shadow 按启用计算，排除用户也计入固定加赠和单笔阶梯。输出字段：

- `principal_quota` 与 `bonus_quota`：本金与加赠合计。
- `bonus_share`：加赠占本金的比例。
- `capped_principal_share`：触及上限的本金占比。
- `records`：参与回放的入账笔数。
- `unrated_records`：本金为 0、无法评估的笔数。
- `sources`：按 `topup`、`redemption`、`admin_quota` 顺序给出每类的笔数、本金与加赠。
- `history_covers_start`：最早一条小时记录是否覆盖回放起点。

回放前后检查 `[history_start_utc, history_end_utc)` 内 60 个完整业务日的未决用量、缺口和汇总版本。`history_complete=false` 时按 `history_reason` 提示不可用，不展示估算金额。`history_covers_start` 单独说明首条记录覆盖情况。没有事件也没有缺口标记的历史时段无法证明曾经发生过消费。
