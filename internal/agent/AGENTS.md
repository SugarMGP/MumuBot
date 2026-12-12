# AGENTS

本目录负责 MumuBot 的运行编排：OneBot 提交、transcript 生命周期、模型请求、同步话题压缩、工具回执和撤回补偿。

## 入口与职责

- `react_agent.go` / `generation.go`：Agent 依赖、工具清单、trpc llmagent、generation 构造、启动停止和运行态查询。
- `session.go`：会话工作集、待处理输入、OneBot 消息 ID、媒体索引和上下文装配。
- `session_compaction.go`：安全压缩候选、checkpoint 应用、token 校准和失败退避。
- `session_failure.go`：失败批次标记与压缩前置门，防止同一批输入被周期重跑。
- `session_tools.go`：工具 transcript 幂等回执、大结果文件和中断修复。
- `session_restore.go`：从 checkpoint、visible 行和 pending input 恢复；不再从 `message_logs` 回灌原文。
- `worker_files.go` / `personal_files.go`：worker 文件字节客户端、life 文件适配器和真实文件/图片投递。
- `compaction.go`：同一主模型的受限压缩器和 `finishCompaction` 提交。
- `run.go`：模型调用边界注入、可见序号、压缩触发和 provider 用量校准。
- `commit.go` / `reorder.go`：到达序号提交、消息落库和自身消息处理。
- `private.go`：好友私聊收发与单任务调度。
- `life.go`：唯一生活主线的运行、装配、摘要检查和首次启动处境。
- `life_scheduler.go`：持久日程的到期投递与睡眠恢复。
- `life_prompt.go`：生活场合的职责说明。
- `capacity.go` / `context_switch.go`：模型切换前的只读容量预览、原模型优先、目标接管整理和容量复查。
- `retention.go`：启动/周期清理、工具结果和文件快照引用回收。
- `recall.go`：撤回标记、待补偿和原消息不改写。

## 编排边界

- QQ 聊天和压缩共用 QQ 档案，life 与 worker 各自的运行和摘要使用独立所选档案；不要恢复 low、后台 Learner、Embedding 或独立压缩模型。
- 主聊天是单次 ReAct，不拆 Planner/Replyer；是否发言最终由模型和工具决定，门控只做前置过滤。
- 每群/每好友只允许一个 think 运行；life 单并发且不占 worker 名额；运行期间新消息进入会话，不创建 rerun，后续正常调度继续消费。
- 思考从会话起始到达序号开始；`BeforeModel` 回调在每个模型边界重新装配并整体替换消息，同一批消息不合并。聊天首次模型请求失败后，同一批本地输入没有更新时不周期重跑；新真人消息、明确唤醒或新内部输入才重新调度。
- 失败批次的上限取自最后一次实际发出的请求装配；think 入口 pending 只说明入口收到了什么，不能替代本次请求真正纳入的输入。
- `conversation_transcript` 是唯一工作集；不要在 `runAgent` 事件流或 `AfterAgent` 另装一套 transcript。
- user transcript 与消息原文在同一事务创建，成功后才发布到内存；assistant 在模型成功后保存；工具 wrapper 在调用前后保存 running/终态回执。
- 模型请求成功后才给本次请求实际包含的 transcript 行写 `visible_seq`；请求失败不推进、不回滚；聊天失败批次等新输入，life 由生活时钟按持久状态最多补试两次、间隔五分钟。
- 模型新返回的 assistant 不在本次请求输入里，不得提前写 `visible_seq`；assistant/tool 的持久化可读性由轨迹本身保证。
- `visible_seq` 按请求消息顺序分配，不能用数据库 ID 重排；代头在前，工具结果在请求它的 assistant 之后。
- 消息写入 transcript 后必须把行号标回同一内存消息对象，真实输入从本次请求实际装配的消息按顺序收集；不要再维护 `VisibleTranscriptIDs` 之类的侧面猜测列表。
- life/worker 的摘要提交在同一事务内完成 visible 序号、检查点边界（life 还含代头替换）；life 摘要保存在 `life_state.context_summary`，代头在摘要提交后重新装配进当前请求。摘要正文不是 file/ref 生命周期根。
- `sleepUntil` 只有在睡眠状态、起床安排和工具回执都成功后才允许收尾当前回合；成功回执后的终结不能依赖下一次模型节点或额外步数，失败继续让模型在剩余步数内修正。
- `readSessionHistory` 的 entries 返回已持久化的 assistant/tool 轨迹，user/observation/agent_message 仍只算实际进入成功请求的输入；单条全文用 `readSessionEntry`。`file_refs` 随消息日志保存，历史返回附件元信息，不把临时 URL 当长期资源。
- 用语参考只给 QQ 本轮读取过的新真人消息，工具回合依附原消息，不改写 transcript 或推进任何额外水位。
- `agent_message` 是独立的会话间内部消息条目，不是真人 user 行；它与真人输入共用会话本地 `Order` 的装配/补入边界，不占用 OneBot `ArrivalSeq`。边界来自实际装配的 pending 快照，压缩重建时同步推进，不靠 ID 集合过滤重复输入。`wake=false` 只保存，不触发新回合，也不作为群门控的强交互。
- 重启恢复必须按 transcript payload 原样恢复 user/assistant/tool/internal 消息，禁止重新渲染已固定正文；Chat、Gemini 的工具图片外移只发生在模型出站副本，Responses 保留原生图文回执，不回写 transcript。
- 遗留 running/planned 工具改成 `unknown`，assistant 工具调用没有对应回执时补 `not_executed`，都不自动重放。
- `run_id + call_id` 是工具回执幂等键；不同 CallID 的重复搜索、读取和多次发言不拦截。
- 普通文本工具结果超过 2000 字符时只把前 2000 字符、原文总长度、截断说明和 `result_ref` 交给模型，完整内容写内容寻址文件；压缩器使用同一外置规则但没有 transcript 行。`readToolResult`、`readSessionEntry`、`readDiary`、`readFile` 保留显式读取窗口；`viewImage` 图片本体保留。只有现存 transcript 的引用闭包（`result_ref`、payload 文本内的 `file_ref`/`image_ref` 和 `r` 嵌套内容）是长期引用根，最后一个引用删除后释放；未挂接孤儿至少保留 24 小时再按启动/每日补扫。
- 投信路由在共享入口一次校验：group/private 可以投 life 和彼此的普通消息，但不能派 worker；worker 只能回报 life；life 可以投给任意会话。life 向 worker 派工时可用 `context_mode=new`，只允许 idle 且无待处理任务的 worker；事务内写 `context_start_id` 并清空旧摘要，旧历史仍可回查。
- 生活日程只在事务内推进并投递，提交成功后才写内存；`life_next` 到期且 life 正在睡时机械恢复 awake，主人私聊的精确 `/wake` 是唯一人工机械唤醒，其他内部信不打断睡眠。
- QQ 睡眠是运行许可：提交时在原文落库后跳过工作集与调度；即时调度、防抖、并发入口、周期扫描和空闲压缩都要检查。
- worker 程序故障回报 life；failed/cancelled 不因周期扫描自动重跑，等 life 明确投来新指令。所有 worker 共用唯一账号和 `/home/worker`，只是并行子 Agent；运行态并发跟启用数量热更新，0 通过 active 停用，不能把并发组件的 0 当成禁用。
- 工具协议层只保留 `BeforeTool`/`AfterTool` 回调、参数规范、顺序执行、未知工具可纠正结果和 `not_executed` 回执修复；不要恢复全局 ToolAction/ToolDedup 或消费水位。
- 压缩只在一轮 think 完整结束后、最后一条 assistant 的实际用量达到窗口 90% 时触发，不设 token 目标或 55% 硬上限；注入阶段按摘要预算和近期原文比例控制占用。
- 模型、人格、MCP 和运行态使用 generation 快照；模型/人格/MCP 等需要热切换的内容替换 generation，并发数与三种单轮步数在下一个 think 生效且不重启进程。每次 think 只取一次配置快照，构造 runner 和连续子步骤都复用它。切换前优先用原模型整理不兼容或超限历史，旧阶段最多 180 秒；生成失败后用目标模型读取兼容材料接管，目标材料不包含旧 reasoning 文本、reasoning 摘要或签名占位，只保留可见正文、工具结果、图片和未完成事项。生成失败与持久化失败分开，后者不能触发模型接管。分批整理必须推进真实检查点；复查通过后保存并替换 generation；普通缩窗保留待处理输入，协议整理按下文的显式规则处理。会话取得维护锁后才获取 generation，排队回合不能继续使用切换前的模型快照。
- 普通压缩候选只包含完整、已可见、协议闭合的旧交互段，保护当前批次、活动工具链、未闭合 CallID 和最近尾部。协议切换另选覆盖末尾不兼容块的闭合前缀，可包含尚未 visible 的已完成输出；事务提交 visible 后再应用内存检查点，无真人来源时只更新概览并保留活跃话题。
- 仅有代头、摘要、系统提醒或待处理输入时没有旧交互，模型切换不要求整理，也不消费待处理输入。存在旧交互但没有安全候选时不设置压缩失败前置门；换模仍按兼容性和目标窗口硬上限判断。重启恢复与切换容量检查包含活跃但拉黑的群，运行许可继续独立检查。
- 压缩器只能读当前会话并使用 `searchTopics`、`readTopic`、`searchHistory`、`readToolResult` 和 `finishCompaction`；不提供 `readHistory`，不能写记忆、情感、便签或外部系统。
- 压缩请求只给模型看本轮候选的局部编号 `[#n]`，`finishCompaction` 用 `ranges`/`anchors` 提交；服务端把编号还原成真实 OneBot 消息 ID，越界只做笔误级修正，明显越界与外部 ID 一律丢弃，不静默改归属。
- 后台可手动整理单个 QQ 会话：`CompactConversationNow` 在维护锁内复用同一套压缩；没有可压缩旧段时只删除本代代头并按当前人格重建，让改过的提示词在下一轮装配时立即生效。
- 压缩失败、覆盖遗漏、预算超限、数据库失败和结果不明都不能删除 transcript；参数不可用按可修正输入错误处理，失败后退避 60 秒；需要压缩却失败时先阻止主模型，冷却后重试压缩，成功才继续。
- provider 返回上下文溢出时允许一次强制压缩后重试主请求；仍失败则保留状态结束本轮。
- 日常模型请求不设置整体超时，只限制连接和 TLS 握手 10 秒；切换时旧模型整理阶段最多 180 秒，目标模型接管仅对请求设置 360 秒无生成进展截止；Agent 关闭时的上下文取消仍然生效。
- 聊天、生活、工作三种单轮步数分别配置，在下一次 think 开始时读取；压缩器步数独立配置。
- 三种单轮步数是该次 think 的总预算；life 自检、连续消费和允许的溢出重试都在剩余预算内，换一个 runner 不重新获得完整步数。
- 切换检查覆盖 QQ 离线、Agent/generation 尚未建立和首次激活；预览只读拼装持久工作集与临时代头。普通缩窗只整理最早待处理输入之前的闭合前缀；协议不兼容必须跨过 pending 时，life/worker 可在真实摘要请求里一并读取并原子推进 visible/checkpoint，未完成事项留在摘要，不伪造工具回执或自动重放动作。
- 发言、戳一戳、贴表情、撤回等外部侧效应仍由工具自身和 OneBot API 保证真实成功，不伪造完成状态。
- 撤回只打标记，不改写 transcript 前缀；后续消息附撤回说明。
- 自己发送的消息写入 `message_logs` 但不额外生成 transcript user 行，因为动作已由 assistant/tool 轨迹表达。
- 群聊/私聊持有 ref-only 文件工具，不能读写个人 home；life/worker 保留 home 路径工具并通过 `createFileRef`/`saveFile` 交接。life 成功结束仍无启用的 `life_next` 时，同一 think 只追加一次自检，独立约定不替代作息；之后明确不安排就尊重，不再记录反复催促。
- 已确认边界：life 不持有定向 QQ 文件/图片发送，由目标群聊/私聊 Agent 发送到当前会话；聊天与 life 统一使用 `getUserProfile(QQ|self)`；life-only `cancelWorker` 只取消当前回合，不删槽位、历史或文件；worker 补真实 `viewImage`（home 路径或 image_ref）与按需 `readFile`，不新增搜索或执行框架。worker 的 QQ 待取附件通过主服务受限回调解析，不持有 QQ 客户端。
- worker 后台任务统一使用命名 tmux、任务目录、日志和退出码文件，不新增 jobs/PTY/完成通知服务。取消模型回合不等于 tmux 任务停止；共享 home 中的其他任务不得擅自接管、修改或停止。
- worker 重启恢复必须直接使用 `max(context_through_id, context_start_id-1)` 作为当前工作集读取边界，不先加载全部旧轨迹再在内存补剪；旧历史仍可经历史工具在保留期内回读。
- MCP 单个服务的初始化和工具发现设置独立有界期限，超时后关闭该服务并继续其它服务；成功连接的长期生命周期仍绑定 Agent 上下文。模型请求本身不设置整体超时。

- life 整次 think 成功后才清除失败与补试状态；连续消费和无安排自检的中间成功不能补充重试次数。新的明确输入和主动睡眠会结算旧补试，睡眠期间不投递失败补试。生活页只读展示 worker 现有状态和 transcript，不另建任务表。

- QQ/life/worker 的人格装配统一使用五段预设：共同人格与规则加各自职责，当前会话编号由程序提供；不恢复作用域标记解析。worker 摘要和代头在同一事务换代，检查点只存背景摘要，不沿用默认的强制继续任务提示。
- QQ 工具表只提供梗百科搜索与固定词条读取，不提供通用网页搜索或抓取；`searchWeb`、`fetchWeb` 由 life 和 worker 使用。

- 切换维护意图阻止新的旧模型调用；受影响回合共用一次 60 秒等待期，之后只取消其在途模型 HTTP 请求，不取消工具上下文。流读取结束或提前关闭都必须注销句柄；取消登记以请求序号隔离后继请求。切换让路不消耗 life 补试、不持久化失败批次。被中断的 worker 保留未完成任务且不进入空闲派工，等 life 明确续办；新代应用成功后按正常准入恢复其他 pending。

- 旧档案本次不可用只根据连接/超时或鉴权、额度、服务端等明确故障判定；上下文超限、参数无效或输出解析错误只让当前会话接管，不使其他会话跳过原模型。180 秒旧阶段期限只作用于模型网络等待，不取消已生成摘要的校验与提交。
