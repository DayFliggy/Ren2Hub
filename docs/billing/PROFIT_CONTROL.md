# 成本与利润管控

利润管控按「渠道 × 模型」核算每 $1 站内标牌用量的 CNY 净收入与上游成本，复用现有[渠道上游倍率](../channel/UPSTREAM_RATIO.md)与[充值加赠](TOPUP_BONUS.md)，在选路时按执行模式隔离亏本渠道，并在改价保存前执行底线门禁。

## 收入与成本公式

全部计算在服务端使用十进制（`shopspring/decimal`）执行，不经浮点舍入。

- **站点实收基准价**：自动优先读取原生配置 `operation_setting.Price`（系统设置「每 USD 额度的支付单价 (CNY)」，与易支付/GMPay 实际支付一致）；当其非正时回落读取 `operation_setting.USDExchangeRate`（系统设置「美元汇率」）。两者均非正时标为汇率不可用（`exchange_rate_unavailable`），选路放行。管理界面显示利润判决未生效，已开启管控时为非豁免渠道记录限频日志。
- **充值加赠折算**：`bonus_mode=auto_cap` 时，若当前[充值加赠](TOPUP_BONUS.md)未启用（无 `on` 阶梯且固定加赠为 0），贡献 `0`；启用时取当前生效组件的理论最高可达加赠率并封顶在 `cap_rate`。`bonus_mode=manual` 时取 `manual_bonus_percent`。
- **净收入与成本上限**：
  - `NetRevenueFactor = SiteChargePriceCNY × (1 - payment_fee_percent/100) × (1 - affiliate_cost_percent/100) / (1 + bonus_rate)`
  - `NetRevenue(ch) = ChannelRatio(ch) × NetRevenueFactor`
  - `CostShare = max(0, 1 - m - b)`（`additive`）或 `max(0, (1 - m) × (1 - b))`（`multiplicative`）
  - `CostCap(ch) = NetRevenue(ch) × CostShare`
- **成本与保本同步系数**：
  - 上游倍率直接读取 `channel_upstream_ratios`，严格遵循代次（`channel_created_time`）与凭据指纹（`credential_fp`），并合法保留非负零倍率（手动 0、解析 0、Sub2API 零高峰倍率）。配置变更或超期时记为陈旧并仅在配置了 `fallback_upstream_ratio` 时降级使用，否则成本未知。Sub2API 渠道按 `sub2api_peak_policy` 决定使用实时高峰倍率（默认 `effective`）或常规解析倍率（`resolved`）；`effective` 要求详情包含组倍率、解析倍率、观测时间与高峰开关，解析值须与用户或组基础倍率及保存的倍率一致。缺失、损坏或数值非法记为 `invalid_sub2api_detail`。开启高峰时另校验时区、时段与倍率，失败记为 `invalid_peak_config`。管理详情、矩阵、试算、选路和同步使用同一校验，无有效备用时成本未知。
  - 采购价继承顺序：单渠道 `recharge_price_cny` → 绑定上游账号 `default_recharge_price_cny` → 全局 `default_recharge_price_cny`。
  - 仅对渠道实际声明的模型核算单模型价差 `ModelPriceRatio(ch, model)`，`Cost(ch, model) = UpstreamRatio(ch) × ModelPriceRatio(ch, model) × RechargePriceCNY(ch)`，`Cost <= CostCap` 判为达标（`ok`），否则为 `fail`。
  - 读取和保存模型价差执行相同校验。配置损坏、重复模型名或非法倍率使该渠道成本变为未知（`invalid_model_price_ratios`），不提供保本同步系数。有效配置未指定的模型按 1 计算。管理详情保留原始 `model_price_ratios` 并返回 `model_price_ratios_valid`。损坏时普通保存被拒，显式修复或确认清空须提交 `repair_model_price_ratios=true`，仍须通过版本校验及利润门禁。
  - `MinSafeFactor = ceil4(RechargePriceCNY × max(ModelPriceRatios_declared) / (NetRevenueFactor × CostShare))`，供上游倍率同步参考。

## 选路接入与脱敏

选路使用进程内双层无锁快照（带代次序列号的输入快照 + 按分钟/汇率/加赠版本索引的判决快照），在配置、加赠、上游倍率、上游绑定和渠道变更时即时推进代次重算；加载中并发失效不以旧数据覆写新代次，漂移重载在锁内单飞合并，判决在下一分钟边界或最早的自动倍率 `fresh_until + 1` 秒失效，续期也通知失效。数据库读取失败时退避 10 秒，只复用代次和售价倍率仍相符的渠道。过期判决须用上一份匹配的完整输入按当前时间重算，过期倍率按备用或未知成本处理。首次读取失败或重载后没有可用判决时，普通请求返回通用 503 `channel_temporarily_unavailable`，保留亲和绑定且不扣费。明确关闭时无需加载成本表。顺序路由在插件重新获取渠道时也复核利润。

- `service/route_candidates.go` 的 `selectQualifiedChannel`（非显式 Pin 时）在**扣除重试已用渠道 `use_channel` 之前**的完整作用域候选集合上执行 `FilterRouteCandidatesByProfit`，防止达标渠道失败重试时误将剩余超限渠道当作全败救回；`acquireBoundRouteChannel`（`boundCapacityOnly` 以外的会话亲和与插件重取）复用同一过滤函数。
- `unknown_cost_policy=pass_warn` 放行未知成本并按渠道、模型及原因每 5 分钟最多告警一次。未知成本日志只报告原因，管控关闭和豁免渠道均不告警。
- `display` 仅展示；`warn` 保留候选并按 5 分钟窗口限频写系统日志；`exclude` 在当前请求作用域（已过滤 Token 倍率上限与私有列表后）内剔除超限渠道。
- 当完整作用域内全部候选均超限时：`block` 全部剔除；`allow_cheapest` 仅保留已知成本等于最低值的**全部并列渠道**（含 0 成本）。按 `treat_as_fail` 排除的未知成本不参与比较，全部未知时无渠道可用。已知最低成本并列时维持负载均衡与故障切换。
- 显式 Pin 与原任务续作（`PinSourceOriginTask`）豁免利润排除；`prefer` 亲和渠道被排除时退回正常选路并清理绑定；`strict` 亲和返回 503 `strict_session_binding_unavailable`。
- 管理员日志 `admin_info.request_policy` 的 `scan` 摘要记录 `profit_excluded`；普通用户错误响应与 `/api/user/model-catalog` 不暴露利润原因、上游成本与毛利数值。管理接口按调用者权限裁剪字段：无 `upstream:read` 时隐藏上游账号与同步系数，非 Root 时隐藏站点财务费率、净收入、成本上限、毛利率及保本系数（含矩阵、详情、试算与门禁警告）且禁止试算全局覆写。

## 改价门禁

启用利润管控后，以下 6 个 HTTP 写入口在进程内串行互斥锁（`WithProfitMutationLock`）下统一执行「读取依赖 → 门禁试算 → 提交写入 → 失效缓存」，防止这些管理写入口并发互相击穿底线；任一依赖加载或试算失败一律返回 `503 profit_control_unavailable` 拒绝写入：

- 手动渠道倍率（`PUT /api/channel/`）——仅在请求显式改变 `channel_ratio` 时复核目标倍率，利润依赖读取或试算失败则拒绝写入；触发阻断时接受 `?force=1` 并记入审计；
- 全局利润配置（`PATCH /api/option/profit-control`）——含启用管控、切换 `exclude`、切换 `treat_as_fail`；对改前已处于排除态且失败模型集合未扩大的历史亏本渠道仅给警告不阻断；
- 单渠道成本配置（`PUT /api/admin/channels/:id/profit`）——逐模型比较精确十进制成本缺口；
- 充值加赠（`PATCH /api/option/topup_bonus`）；
- 上游账号默认采购价（`PATCH /api/admin/upstreams/:id`）；
- 上游绑定同步系数（`PATCH /api/admin/upstreams/:id/bindings/:channel_id`）——对缺失或过期的 Sub2API 绑定先只读刷新 `channel_upstream_ratios`（不提前改写 `channel_ratio`），再按最新倍率执行门禁；若预探测失败导致无法投影目标售价且未带 `?force=1`，一律返回 `503 profit_control_unavailable` 并拒绝提交同步配置，杜绝后续定时任务延迟写入未经门禁校验的亏本售价。

触发阻断且未带 `?force=1` 时返回 `409 Conflict`、`code="MARGIN_BELOW_FLOOR"` 与受影响渠道清单，前端弹出确认框后携带 `?force=1` 保存并记入审计日志。渠道表单修改 `channel_ratio` 时，前端先调用 `POST /api/admin/profit/evaluate` 试算，失败则提示错误并阻止提交，触发阻断则弹窗确认并以 `PUT /api/channel/?force=1` 保存；服务端对原生 `PUT /api/channel/` 独立复核，不能依赖前端门禁。后台定时上游倍率同步不属于该 HTTP 写入口，仍按上游绑定同步流程处理。改善毛利方向的修改仅返回警告不阻断。

## 数据与接口

- `profit_control_configs`：版本化追加表，`expected_version` CAS 写入，不写 `options` 表。
- `channel_profit_configs`：按 `channel_id` 主键，带 `channel_created_time` 代次隔离与 `version` CAS，由 `channel_upstream_ratio` 定时任务的孤儿检查唤醒并清理孤儿行。
- `upstream_accounts.default_recharge_price_cny`：上游账号默认采购价（CNY / $1）。

| 方法与路径                           | 权限            | 说明                                              |
| ------------------------------------ | --------------- | ------------------------------------------------- |
| `GET /api/option/profit-control`     | Root 会话       | 读取当前全局利润配置及自动实收单价/加赠           |
| `PATCH /api/option/profit-control`   | Root 会话       | CAS 保存新版本（支持 `?force=1`）                 |
| `GET /api/admin/profit/matrix`       | `channel:read`  | 实时渠道利润矩阵（按角色与 `upstream:read` 裁剪） |
| `POST /api/admin/profit/evaluate`    | `channel:read`  | 改价/改系数/改采购价/改加赠/改配置 what-if 试算   |
| `GET /api/admin/profit/channels`     | `channel:read`  | 渠道列表批量利润摘要（最多 500 ID）               |
| `GET /api/admin/channels/:id/profit` | `channel:read`  | 单渠道成本配置与实时判决                          |
| `PUT /api/admin/channels/:id/profit` | `channel:write` | CAS 保存单渠道成本与覆写（支持 `?force=1`）       |
