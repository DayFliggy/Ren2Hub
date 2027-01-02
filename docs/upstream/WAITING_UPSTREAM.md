# 等待上游与本地合同边界

下表的问题与冻结同步目标（见[同步账本](SYNC_LEDGER.md)）的上游源码相同，没有在本地修复。其中已有精确诊断的项目冻结为 12 个已知失败指纹和 30 个后续阻断，集合不扩大，规则见[本地测试方案](../testing/LOCAL_TESTING.md#已接受的原生差异)。本表不自动创建 issue、PR 或定时任务；上游 issue 的状态在每次同步时复核。

## 共有问题

以下条目由当前源码核实。计费风险取决于渠道、定价规则和上游的实际解析方式。带审计编号的条目原对照 `48f9df96e`（下文所引上游行号仍指 `48f9df96e`）并在推进至冻结上游 `6627f0e3f` 时复核确认均未修复；本地改造文件只声明相关行为同源，不声明整文件相同。结论为静态核对，不代表运行验证。

| 问题                                                  | 源码位置与触发                                                                                                                                                                                                                                                                                                                                   | 上游关联及处置                                                                                                                                                                                                                                                                                                                     |
| ----------------------------------------------------- | ------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------ | ---------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| N1 remix 使用公开任务 ID                              | `relay/relay_task.go` 的 `ResolveOriginTask`；公开 ID 与供应商 ID 不同                                                                                                                                                                                                                                                                           | [#4120](https://github.com/QuantumNous/new-api/issues/4120)、[#4946](https://github.com/QuantumNous/new-api/pull/4946) 未合并，等待上游。真实入口先被 N2 阻断，分层 Go 诊断保留                                                                                                                                                    |
| N2 原生 remix 空渠道上下文 panic                      | 同函数使用尚未初始化的 `ChannelMeta`；原生 `/v1/videos/:task_id/remix`                                                                                                                                                                                                                                                                           | [#4121](https://github.com/QuantumNous/new-api/issues/4121)、[#7676](https://github.com/QuantumNous/new-api/issues/7676)。必须以具体的 nil pointer 栈识别，不能接受任意 500；评估后暂不本地修：需同时调整原生 remix 流程与路由发布豁免                                                                                             |
| N3 remix 动作变成新生成                               | `relay/channel/task/jsplugin/adaptor.go` 原生验证覆盖动作                                                                                                                                                                                                                                                                                        | 等待上游。真实入口的后续动作和不支持 remix 的供应商行为受 N2 阻断，不能算通过                                                                                                                                                                                                                                                      |
| A5 原任务模型与错误顺序                               | `middleware/distributor.go`、`relay/relay_task.go`；受限 Key remix、任务不存在或存储失败                                                                                                                                                                                                                                                         | [#5327](https://github.com/QuantumNous/new-api/pull/5327) 已关闭未合并；不吸收其跳过模型限制的方案                                                                                                                                                                                                                                 |
| A7 继承倍率及表达式用量                               | `relay/relay_task.go` 和提交估算；续作时长与尺寸、缺少 `UsageFacts`                                                                                                                                                                                                                                                                              | 等待上游；原生 HTTP 的后续计费断言受 N2 阻断                                                                                                                                                                                                                                                                                       |
| 原生与插件的实际平台归属                              | `relay/relay_task.go`；`middleware/task_plugin.go` 准备阶段使用首个候选的元数据                                                                                                                                                                                                                                                                  | 多个候选与实际执行插件不一致时仍待上游；准备阶段的校验不等于实际执行的保证                                                                                                                                                                                                                                                         |
| MJ 与插件的存储错误分类                               | `relay/mjproxy_handler.go` image-seed 的 `GetByMJId` 吞错；`middleware/task_plugin.go` 存储失败仍用 not_found code；`getTaskOriginModelName` 吞错                                                                                                                                                                                                | 保留错误诊断并等待。image-seed 非满载的准入错误仍为 400 `code=4`，不声称统一 503                                                                                                                                                                                                                                                   |
| MJ simple-change、模型限制和 HTTP 配置                | 只有 content 的 simple-change 映射为 change；image-seed 模型限制；全局 MJ HTTP 客户端                                                                                                                                                                                                                                                            | 与上游相同；本地只保留原渠道准入接点，不扩展协议和错误语义                                                                                                                                                                                                                                                                         |
| 渠道测试的参数覆盖错误来源                            | `controller/channel-test.go` 自行包装 `ApplyParamOverrideWithRelayInfo` 的失败，请求值类型不符也成为 `channel_param_override_invalid`，定时测试可能据此判定渠道失败                                                                                                                                                                              | 上游 #8345（1c63cc8c9）只改了中继入口；b388、1c63cc8c9 和冻结点 3a407cc9b 相同；等待上游                                                                                                                                                                                                                                           |
| 较早的成功请求覆盖较新的亲和绑定                      | `middleware/distributor.go` 在请求处理结束后按 HTTP 状态调用 `service.RecordChannelAffinity`，后者写入会话键时不核对当前绑定；同一会话里较早派发到旧渠道的慢请求成功时，会覆盖其间已写回的新绑定。本地 strict 清绑定只在删除前重读，读与删之间写入的新绑定同样会丢失                                                                             | 写回逻辑与 b388 相同，`ClearCurrentChannelAffinityCache` 与 b388 相同。本地只在 `RecordChannelAffinity` 加了一个接点：prefer 请求因绑定渠道严重降档临时退出且未开启 `switch_on_success` 时不写（见[统一路由](../routing/UNIFIED_ROUTING.md)），其余路径照上游写回。要原子化须让原生写入参与同一把锁或版本，`cachex` 不改；等待上游 |
| Kimi 消息级工具与生成参数缺失                         | Chat 原生消息保留 `tools`（`relaykit/dto/openai_request.go:508`），转 Claude 或 Responses 时丢失（`relaykit/relayconvert/internal/oai_chat/to_claude_messages_req.go:142`、同目录 `to_oai_responses_req.go:136`）。Responses 转 Chat 也未映射 `stop`、`top_k`、`min_p`（`relaykit/relayconvert/internal/oai_responses/to_oai_chat_req.go:65`）。 | 转换可静默改变生成和工具行为。等待上游。                                                                                                                                                                                                                                                                                           |
| 图片参数覆盖失败被记作任务已受理                      | 图片任务插件校验失败可设置 `NoRetry`（`relay/channel/task/jsplugin/adaptor.go:178`）。`decideTaskRetry` 将其停止原因统一记为 `task_accepted`（`controller/relay.go:992`）。                                                                                                                                                                      | 仅诊断分类有误。此处在提交前已拒绝任务。                                                                                                                                                                                                                                                                                           |
| 上游 billing_usage 旁路字段影响计费                   | `service/billing_usage.go:19` 优先采用响应中的 `billing_usage`；`relaykit/dto/billing_usage.go:240` 在 source 或 semantic 可识别且用量非零时将其作为结算用量，不要求与顶层 usage 一致。上游或中转提供的旁路字段因此能改变计费，构成信任边界风险。                                                                                                | P2；与冻结上游 `48f9df96e` 相同，等待上游。                                                                                                                                                                                                                                                                                        |
| BILL-3 · P2 · 在途任务及音频结算重新取价              | `controller/relay.go:786` 保存 ModelRatio，但 `service/task_billing.go:381,401` 重取当前模型倍率；`service/quota.go:52,262` 重取 completion/audio 辅助倍率。管理员改价可追溯影响在途结算。                                                                                                                                                       | 冻结上游 `service/task_billing.go:386` 的 RecalculateTaskQuotaByTokens、`service/quota.go:49` 的 calculateAudioQuota 同源，最新未修；任务会形成旧渠道倍率乘新模型倍率，非表达式按量路径不具备完整价格冻结保证。                                                                                                                    |
| 插件 · P2 · Seedream 张数与载荷不一致                 | `plugins/tasks/doubao/plugin.js:663,978`；generated_images 与实际载荷不一致时抛错，宿主 `relay/channel/task/jsplugin/adaptor.go:320` 的 AdjustBillingOnSubmit 保留原预扣，可能多收，见[既有披露](NATIVE_B388_DISCLOSURES.md)。                                                                                                                   | Doubao JS 与冻结上游全字节一致，最新未修；保持已有计费风险登记，不把异常张数当正确结算。插件系统跟随上游，不做本地补丁。                                                                                                                                                                                                           |
| 插件 · P3 · Doubao 空 duration                        | `plugins/tasks/doubao/plugin.js:864,874,960,1062`；空 metadata.duration 原样合入请求，估算按最大时长预扣；完成时 tokens 可重算，较高预扣不等于最终多扣。                                                                                                                                                                                         | JS 与冻结上游全字节一致，最新未修。插件系统跟随上游，不做本地补丁。                                                                                                                                                                                                                                                                |
| 插件 · P3 · Jimeng 固定时长与 req_key 校验            | `plugins/tasks/jimeng/plugin.js:224,376,548`；非 V3 静默发送和计费 5 秒；openai_video 校验按模型推导 req_key，提交却优先 metadata.req_key，存在校验与提交不一致。                                                                                                                                                                                | JS 与冻结上游全字节一致，最新未修；固定 5 秒是参数改写，非计费偏差。插件系统跟随上游，不做本地补丁。                                                                                                                                                                                                                               |
| 插件 · P3 · Google/Vertex 顶层 resolution             | `plugins/tasks/google/plugin.js:416`、`plugins/tasks/vertex-ai/plugin.js:653` 的 openai_video 解码保留并校验顶层 resolution，Veo 提交却从 metadata.resolution/size 取值，可能丢失用户所选分辨率。                                                                                                                                                | 两份 JS 与冻结上游全字节一致，最新未修；Vertex Gemini Omni 有单独读取顶层分辨率的分支，不泛化到该模型。插件系统跟随上游，不做本地补丁。                                                                                                                                                                                            |
| 定价 · P2 · 模型广场排序配置并发读写竞争              | `setting/operation_setting/model_square_setting.go:40`、`service/model_square_order.go:83`、`setting/config/config.go:264`；管理员保存或 `SyncOptions` 持 `OptionMapRWMutex` 原地改写全局 `modelSquareSetting` 字段与切片，而并发读取 `/api/pricing` 或目录无锁读取该结构体。                                                                    | 与冻结上游 `bc4b67acf`（#8454）同源，等待上游在配置层统一并发快照。                                                                                                                                                                                                                                                                |
| 渠道 · P2 · 编辑渠道清空 `other` 字段被 GORM 零值忽略 | `model/channel_edit.go:36`、`controller/channel.go:1310`；编辑 Azure 渠道清空 `other`（默认 API 版本）发送空字符串时，GORM 结构体 `Updates(channel)` 忽略零值字符串，旧版本保留不变。                                                                                                                                                            | 与冻结上游 `910718fc6:model/channel.go` 的 `Channel.Update()`（`DB.Model(channel).Omit("key").Updates(channel)`）完全同源，等待上游改为显式字段更新。                                                                                                                                                                              |

插件核对边界见[同步账本](SYNC_LEDGER.md)。任务插件按原生协议处理；宿主保留单 Key、去分组和能力发布接点。

重复请求字段已由本地入口合同拒绝，见[同步账本](SYNC_LEDGER.md#现行本地差异)的 `request-field-consistency`。

## 请求插件旧模型名单

`setting/request_plugin_setting/config.go` 只给插件声明的 `plugin_scope.models` 做旧版字面名称兼容。手动选择的全局或渠道实例使用 `Instance.Models`，没有区分新旧规则的版本标记。升级前的字面名称 `re:alpha` 在 `relay/requestplugin/plan.go` 中也会命中 `beta-alpha`，`re:[` 则可能阻断整表保存。

升级前复核这些实例，确需匹配字面名称时使用锚定并转义的规则，例如 `re:^re:alpha$`。已配置的合法正则与旧名称无法从文本区分，批量转义会改变管理员设置。等待上游给出有版本依据的兼容方案。验收需同时覆盖旧全局和渠道绑定、新正则及再次保存。

## 流式计费与余额提醒

Chat 和 Messages 转 Responses 时，零次上报或打开页面仍可能比直连多计搜索费。这里保留上游行为，后续同步按[资金 API](../billing/API.md)和[功能链路测试](../testing/FUNCTION_CHAINS.md)复核。

空失败已按协议终态、可计费输出与客户端状态判定，见[资金 API](../billing/API.md)。已验证的转换路径见[功能链测试](../testing/FUNCTION_CHAINS.md)，以下边界仍需单独核对。

- **直连 Chat 重复结束**。直连 `/v1/chat/completions` 收到空流后退回预扣并记录一次错误，但客户端先收到 `[DONE]`，随后收到错误和第二个 `[DONE]`。`relay/channel/openai/helper.go` 在免扣判定前写结束块，`controller/relay.go` 走流式错误响应再次结束。验收应检查错误先于唯一的结束标记，并保持已写出后不重试。
- **Bedrock 空流未标记**。单独用本地 AWS SDK 测试客户端向 `relay/channel/aws/relay-aws.go` 的 `awsStreamHandler` 返回空事件流。开启免扣后仍以 EOF 结束、返回用量对象且无错误，`EndedWithoutEvent()` 为假，无法触发免扣判定。该测试仅覆盖 InvokeModel 流处理，未验证最终扣款或真实供应商。
- **余额恢复后可能漏提醒**。`service/quota.go` 的 `walletQuotaReminderDue` 分开读取余额和更新标记。在批处理和模拟 Redis 两种环境下，按 `model/quota_reminder.go` 的调用次序交错操作，阈值 50，读到余额 40 后先充值到 60，再用旧余额取得标记。随后余额降至 49 时无法再次取得标记。此验证覆盖标记状态，未发送真实通知。
- **缺失收件配置也保留标记**。按应用默认通知次数上限测试，分别留空邮箱、Webhook、Bark、Gotify 的必要配置。`service/user_notify.go` 的 `NotifyUser` 均跳过投递并返回成功，按 `service/quota.go` 的错误处理规则保留标记，低余额下再次申请均失败。后续补齐地址仍可能被旧标记阻挡。

## 协议转换待修复项

独立模块 `relaykit` 中以 `GOWORK=off go test -timeout 60s -tags pending_upstream -run '^TestPending' ./relayconvert/internal/oai_chat ./relayconvert/internal/gemini_chat ./relayconvert/internal/oai_responses` 复现以下三项。诊断保留目标行为断言，未加入已接受失败清单。

- `TestPendingToolStrict` 检查 Chat 转 Responses 的函数参数约束。显式 `strict=true` 和 `strict=false` 都会丢失。
- `TestPendingGeminiJSONSchema` 检查 Gemini 转 Chat。只给 `parametersJsonSchema` 时函数参数模式丢失。
- `TestPendingTerminalRefusal` 检查 Responses 流转 Chat。只有终态快照包含的拒答未输出。

## 上游候选修复

下列 PR 尚未合入冻结目标，不改变现有诊断清单。吸收前按合入版本复核。

- [#8549](https://github.com/QuantumNous/new-api/pull/8549) 涉及 `UpdateOption` 的写库错误，仍需检验内存配置与持久化结果是否一致。
- [#8580](https://github.com/QuantumNous/new-api/pull/8580) 处理 Gemini 输出前收到错误帧，无法覆盖上述零事件场景。
- [#8350](https://github.com/QuantumNous/new-api/pull/8350) 处理严格亲和的首次占位，尚须分别验证 HTTP 200 后流失败的写回，以及先发后完成请求覆盖后发绑定。
- [#8457](https://github.com/QuantumNous/new-api/pull/8457) 涉及任务退款后的用量统计，不能补上 BILL-4 的退款触发。
- [#4946](https://github.com/QuantumNous/new-api/pull/4946) 涉及 Remix 任务 ID，仍需核对 N2 的空渠道上下文。

## 待核实

- xAI X Search 已按抓取的帖子数和用户数记录用量（`relay/channel/xai/web_search.go:17`）。该计数与供应商实际账单的关系待核实。
- Responses 转 Gemini 1.x/2.x 时，转换器把工具图片与 functionResponse 放在同一轮的不同 part（`relaykit/relayconvert/internal/oai_responses/to_gemini_chat_req.go:127,149`）。Vertex 是否拒收待核实。
- Codex 客户端注入的 agent 输出可能缺少配对的工具调用。独立输出在实际 Responses 供应商上的受理行为待核实。
- Claude 工具结果转 Responses 时，只含未知块会保留原内容。混合已识别内容与 `tool_reference` 时会丢弃未知块（`relaykit/relayconvert/internal/claude_messages/to_oai_responses_req.go:285`）。保留未知块时供应商是否拒收尚未复现。

## HTTP 流失败后的会话亲和写回

在[同步账本](SYNC_LEDGER.md)记录的冻结点，`middleware/distributor.go` 在处理请求后根据 HTTP 状态码写回亲和。客户端已收到 200 后，即使上游最终失败，`SwitchOnSuccess` 也可能把会话绑定到最后一次尝试的渠道，或者续期原绑定。此项单独跟踪，不计入上表的冻结诊断。

复现使用真实路由 `POST /v1/messages`、启用亲和的 Claude 模型和本地模拟上游。请求设置 `stream: true` 和可命中规则的 `metadata.user_id`。处理结束后用同一会话键查看绑定：

- 开启心跳，等客户端收到 `: PING` 后让所有上游尝试返回 529。也可先发送文本增量，再返回 Claude `error` 事件。这两种情况都应保留原绑定和原到期时间，首次请求应保持未绑定。
- 正常输出并以 `message_stop` 完成时，应绑定最终接单的渠道。上游已受理、客户端读到输出后主动断开时，保留对已接单渠道的续期。
- `GET /v1/responses` 的 WebSocket 使用独立的绑定时机。上游接受首个 `response.create` 并返回 `response.created` 时即可绑定，接受之前直接返回错误应保持未绑定。

上游验收应结合最后一次尝试的受理情况和明确的协议失败事件。仅凭 HTTP 200、已记录结果或流是否正常结束，无法区分以上情况。

## 本地合同，不属于等待上游

续作倍率上限、自动与顺序路由、即时并发、路由观测、预览范围、路由表锁序是 Ren2Hub 定制，行为见[统一路由](../routing/UNIFIED_ROUTING.md)。续作只豁免所选渠道列表，超出当前 Key 上限须在占槽和预扣前拒绝。插件错误净化仅放行宿主生成的 `channel_ratio_exceeded`，不放行任意供应商错误。锁序验收必须跑真实的 MySQL 和 PostgreSQL，SQLite 不能证明行锁安全。

普通 HTTP 成功路径里，客户端断开后供应商的在途尝试继续，结束后结算一次、释放一次；不做立即取消传播和退款。

fence/version 键沿用上游 #8218 的同槽标记（`model/user_auth_cache.go:29,33`）。本地仍是单节点合同，保留这一键结构不表示应用支持 Redis Cluster。
