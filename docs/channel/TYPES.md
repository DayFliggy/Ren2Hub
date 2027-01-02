# 渠道接入

渠道类型编号和设置采用NewAPI定义，权威来源为 `constant/channel.go`、`relay/channel/` 和 `relaykit/dto/channel_settings.go`。不得重新编号或根据名称推断协议能力。

保留普通API Key的OpenAI兼容、Claude、Gemini、Azure、Vertex、AWS及其他原生适配器，以及NewAPI类型60的网关互联和任务插件绑定。AWS支持原生Bedrock/Mantle设置，Vertex API Key使用显式project设置；具体字段必须按当前DTO及管理UI提交。

旧 Codex/type 57 专用渠道和io.net已退役，不能创建或通过旧隐藏路由继续使用。站点OAuth登录与普通供应商API Key是不同产品边界，继续保留。渠道默认值、代理、密钥池、模型映射、参数/请求头覆盖采用上游规则；保留渠道倍率和无等待并发上限，不恢复供应商订阅额度窗口。

实际可执行性由 Token 自动/顺序路由、模型、端点、渠道状态、倍率上限、原生约束及插件声明共同决定，不再使用业务分组。Token私有列表只缩小范围，见[路由](../routing/UNIFIED_ROUTING.md)。对余额查询、模型发现或错误处理的额外声明应以当前控制器及回归为依据，不能复用旧版本的验收结论。

公开定价汇总启用渠道的端点，Token 目录只展示可见渠道的端点。类型 61 按模型合并任务协议与已启用的中继路由。显式指定任务模型时，通配 Chat 路由不额外提供 Chat 能力。纯提供商关闭全部推理路由后端点列表为空。读取目录不重写渠道设置。

渠道排序读取 `GET /api/channel/priority/order` 的完整快照。管理员在 Vue 中拖拽或用键盘调整时，先以 `preview=true` 调用 `POST /api/channel/priority/reorder`，确认时带原版本提交。版本冲突需刷新并重新选择，取消预览不写入。读写分别要求渠道读取和写入权限。

巡检、恢复和手动测试共用 `channel_test` 任务锁。`monitor_setting.auto_test_channel_minutes` 默认 10 分钟，`monitor_setting.channel_recovery_minutes` 为零时继承生效的巡检间隔，正值独立计时。`CHANNEL_TEST_FREQUENCY` 以正整数分钟覆盖间隔并隐式开启测试，`CHANNEL_TEST_ENABLED` 显式开关优先。环境变量不改变范围或保存值。`GET /api/option/` 的顶层 `channel_monitor` 返回节点、实际开关、两项间隔、模式、并发和覆盖来源。仅恢复模式不巡检正常渠道。

恢复须在事务中确认仍为自动停用且凭据未变。只有实际提交的状态变化计入 `enabled` 或 `disabled`。失败摘要 `recovery_failures` 最多保留 50 项，超出数量记入 `omitted_failures`。摘要仅含渠道、模型、原因类别、状态码、耗时及适用阈值。运行中任务缺少对应锁且超过 60 秒未更新时，后台按失败回收。

定时巡检和后台“测试全部渠道”跳过生图请求。管理员可在单渠道弹窗手动测试同步生图。无法探测的渠道、模型或协议返回 `channel_test_unsupported`，前端标记为跳过，清理失败模型时保留。自动跳过的生图记入 `skipped`，不支持的探测记入 `unsupported`，两者均不计入 `tested`。本地准备失败计入失败数，保留原延迟、测试时间和启停状态。

创建渠道成功响应保留 `success` 等原字段，并返回 `data.ids` 和 `data.results[{input_index, channel_id}]`；只有一个创建结果时同时返回 `data.id`。批量输入按原输入位置关联结果，每行一条渠道。校验失败、数据库错误或事务 panic 不返回成功或半套 ID。

余额能力由原生适配器和提供商插件声明共同决定。type 61 插件导出余额能力时可查询，每条渠道一份结果；普通不支持余额查询的类型仍拒绝。更新全部余额创建系统后台任务，通过 `/api/channel/update_balance/task/:task_id` 查询进度。通用插件支持账号登录（再次登录替换渠道里的凭据）、凭据摘要、刷新和后台维护；旧 Codex 专用渠道不恢复。

任务插件绑定需要 `channel.sensitive_write` 和 `task_plugin.bind` 两项权限，缺任一项时表单不显示绑定选择，缺 bind 时类型列表不提供 type 61。`UpdateChannel` 拒绝任何不带 bind 却携带 type 61 的请求，所以没有 bind 的管理员编辑 type 61 渠道时，表单不发送类型、`setting` 等敏感字段，存储值保持不变；有完整权限时，type 61 每次都重发完整 `setting`，因为 `validateChannel` 在读取库内渠道前就检查 `task_plugin_key`。type 60 的绑定集合是 `task_plugin_key` 与 `task_extend_plugin_keys` 的并集（`ChannelSettings.TaskPluginBindings`），表单按并集回填，只有集合变化时才改写这两个字段，并保留 `setting` 的其他键。

前端类型目录 `ADMIN_CHANNEL_TYPE_META` 覆盖 `constant/channel.go` 的全部已知类型，名称取上游 web `CHANNEL_TYPES`（上游注释掉的 6、9–13、21 也保留名称），由 `channel-type-ids.json` 契约夹具防止遗漏。新建只提供带 `creatable` 的 19 种类型（1、3、4、14、17、20、24、25、33、40、41、43、48、58–63）；其他已知类型可以查看并编辑通用字段，表单锁定类型选择，不发送 `other`、`settings` 等类型专属字段。前端不认识的类型显示“未知类型”，表单禁止保存。

渠道列表按后端 `lab.id`（`model/channel_lab.go`）分组，前端不再派生 `supplier` 或 `lab_*` 字段；`labDisplayName()` 把 `unknown`、`mixed` 两个分类显示为“未识别厂商”“多个厂商”，渠道列表、工具栏厂商筛选、自动路由面板和运行详情共用它。工具栏的关键词或模型筛选任一非空时改用 `/api/channel/search`，与上游一致；原生 `/api/channel/` 不读取 `model`。`lab.source` 为 `invalid_mapping` 的渠道归入“未识别厂商”，行内另标“模型映射无效”。契约夹具 `channel-list.get.json` 由真实 `/api/channel/` 处理器生成。

一条渠道只保存一把 Key，提供商插件渠道只保存一份凭据；多个 Key 或多个账号各建一条渠道，批量创建把每行 Key 建成一条渠道。渠道状态就是这把 Key 的状态，列表和运行详情不显示 Key 级状态。
