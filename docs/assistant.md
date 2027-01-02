# AI 助手与消息事件

聊天和离线补发只走局域网，不依赖 AI。默认关闭助手。私聊或群聊中输入 `/ai` 查看目标和确认命令，查看状态不读取聊天正文，也不会调用模型。`/bot stats` 仅统计当前进程收发事件，不保存正文或会话 ID，繁忙时可能漏计。

## 首次使用

在 **启动 ChatCli 的环境** 中指定提供方和模型。已有后台进程时先执行 `chatcli stop`，重新启动才会读取新环境。请用密钥管理器注入对应的密钥变量，不要把密钥写进聊天、命令参数、URL、脚本或仓库。以下示例假设已设置 `DEEPSEEK_API_KEY`，把模型 ID 替换为账号可用的 Chat Completions 模型。

```sh
export CHATCLI_AI_PROVIDER=deepseek
export CHATCLI_AI_MODEL='<模型 ID>'
chatcli
```

进入会话后先用 `/ai` 核对目标。运行 `/ai test` 只显示连接测试的确认命令。每次输入完整命令，例如 `/ai test confirm deepseek`，才会调用该模型，使用固定测试提示，不读取消息，仍可能计费。仅返回 OK 视为通过。每次调用限时 30 秒。交互界面用 `/ai cancel` 丢弃预览或取消请求，行模式同步等待。取消无法撤回已发出的数据，也不保证停止计费。

### 本机配置

`/ai config` 查看来源和有效目标。用 `/ai config use deepseek MODEL` 或 `/ai config use ollama MODEL` 为当前加密库选择提供方和模型。不填模型时采用环境中的模型。私聊共用一个库，每个群单独配置。只保存提供方和模型名，不保存凭据、服务地址和程序路径。密钥和自定义地址仍需在启动环境提供。不要把密钥当成模型名输入。`/ai config off` 禁用本库助手，`/ai config reset` 恢复启动配置。启动时显式设置 `CHATCLI_AI_PROVIDER=off` 可以禁用所有库的助手。

## 选择范围、预览与确认

| 示例 | 作用 |
| --- | --- |
| `/ai preview summary last:10`、`/ai preview todos` | 摘要、待办 |
| `/ai ask #8-12 什么时候交付？`、`/ai ask none 介绍一下 Go` | 基于选中的消息提问，或仅发送问题 |
| `/ai unread`、`/ai meeting last:15` | 未读摘要、会议纪要 |
| `/ai reply #7`、`/ai polish 明天方便吗？` | 草拟回复、润色手写草稿，草稿不带聊天记录 |
| `/ai translate #7 英语`、`/ai explain #6`、`/ai review #4-8` | 翻译、解释、审查选中的文本 |
| `/ai find last:20 发布计划` | 在限定范围找证据，要求模型引用消息编号 |

使用 `/ai preview TASK [范围] [问题、语言或草稿]`。除 summary、todos 外可省略 preview。范围支持 `last:1` 至 `last:20`、`#N` 和最多 20 个编号的闭区间 `#N-M`。回复、润色、翻译、解释和审查默认取最近一条，其他默认最多 20 条。未读筛选只在当前页最近 100 个编号内进行，不触发已读回执。输入问题、草稿或目标语言最多 512 个 UTF-8 字节。

先阅读本机预览，用 `/ai page N` 翻页，核对所有内容和服务目标后再输入末尾确认命令，例如 `/ai confirm deepseek`。两分钟内有效，只用一次。切换会话、配置或预览内容变化时请重新预览。后续新消息不会追加到请求。保留旧版 `/ai summary confirm deepseek`、`/ai todos confirm deepseek` 等命令，它们直接授权最近消息，不经过预览。建议先预览。

## 提供方

所有 HTTP 后端都使用 `CHATCLI_AI_MODEL`，请求为非流式的 `POST …/chat/completions`。仅使用下表中对应的密钥。不会自动切换后端、跟随重定向或使用环境代理。

| CHATCLI_AI_PROVIDER | 配置和目标 | 摘要命令 |
| --- | --- | --- |
| `deepseek` 或 `ds` | [DeepSeek](https://api-docs.deepseek.com/) · `DEEPSEEK_API_KEY` · api.deepseek.com | `/ai summary confirm deepseek` |
| `openai` | [OpenAI](https://platform.openai.com/docs/api-reference/chat/create) · `OPENAI_API_KEY` · api.openai.com | `/ai summary confirm openai` |
| `qwen` | [阿里云百炼](https://help.aliyun.com/zh/model-studio/compatibility-of-openai-with-dashscope) · `DASHSCOPE_API_KEY` · dashscope.aliyuncs.com | `/ai summary confirm qwen` |
| `compatible` | 专用 `CHATCLI_AI_API_KEY` 和 `CHATCLI_AI_BASE_URL`，例如 `https://example.org:8443/v1` | `/ai summary confirm compatible example.org:8443` |
| `ollama` | [Ollama](https://docs.ollama.com/api/openai-compatibility) · 固定 `http://127.0.0.1:11434/v1`，无需密钥 | `/ai summary confirm ollama` |
| `llama` | Linux 本机 llama.cpp 和 `CHATCLI_GGUF`，无需 API 配置 | `/ai summary confirm` |
| `cli` | Linux 本机受信任的 `chatcli-ai` 适配程序 | `/ai summary confirm cli` |

自定义服务必须使用证书有效的 HTTPS 基础地址，不能包含凭据、查询串、片段或百分号转义。不要包含末尾的 `/chat/completions`。确认时必须写出主机及配置中的端口。内置云服务忽略自定义地址。若百炼使用专属区域或工作空间域名，选择 `compatible` 并单独配置密钥。

## 本机模型与 CLI

- Ollama 使用已下载的本地模型。核实监听端口的进程及其联网设置。ChatCli 拒绝名称含 `cloud` 的模型，但无法判断别名背后的处理位置。
- Linux 上安装可信的 [llama-completion](https://github.com/ggml-org/llama.cpp/blob/master/tools/completion/README.md)，指定 `CHATCLI_GGUF=/opt/models/chat.gguf`。使用普通文件的绝对路径。仅设置该变量也会沿用原来的离线模式。ChatCli 指定 `--offline` 并通过匿名管道传递正文。
- 以上本机程序中的 `llama-completion` 和 `chatcli-ai` 必须在 PATH 或 `/usr/bin` 中，解析后的文件及各级目录由 root 持有，组和其他用户不可写。运行 ChatCli 无需 root 权限。
- `cli` 直接执行 `chatcli-ai`，无参数。程序从标准输入读取一次 UTF-8 提示，成功时向标准输出写入最多 8192 字节纯文本并返回 0，失败返回非零。仅传入 HOME、固定 PATH 和 LANG。适配程序应禁用工具、文件访问、会话保存和日志，禁止将输入展开到命令行或执行输入内容。不要启动脱离进程组的后台任务。

例如，管理员可为已登录且已限制权限的 Codex 安装如下适配程序。请替换为受信任的可执行路径，使用专门的受限运行环境。只读模式本身仍然允许读取文件。

```sh
#!/bin/sh
exec /opt/codex/bin/codex exec --skip-git-repo-check --ephemeral --ignore-user-config --sandbox read-only --color never -
```

对接 [Antigravity CLI](https://antigravity.google/docs/cli/headless/) 时，适配程序可将标准输入整体编码成一条 `{"event":"user","message":{"content":"…"}}`，用 `--input-format stream-json --output-format stream-json` 处理，只输出成功的 `result.response`。不要用 `-p` 传递聊天正文。无法限制工具或数据留存时，请勿使用该适配程序。

## 数据边界

每次最多 20 条当前会话文本，跳过已撤回、已删除的消息，按整条保留最新内容，用户输入和消息合计最多 8 KiB。助手尝试遮盖常见凭据、网址、邮箱、IPv4 地址、长数字和设备标识。规则不能可靠识别姓名、代码、变形密钥等敏感内容。看到遗漏请取消并缩小范围。**提供方可以读取明文**，包括通过本机程序转交的云服务。请先取得参与者同意，核实服务商的数据留存政策和费用。希望完全离线时使用可信的离线 llama.cpp 或保持关闭。

ChatCli 不把提示写进日志、命令行、环境或临时文件。第三方程序有自己的权限和数据策略。结果仅在当前界面显示，最长 4096 个 UTF-8 字节，可能留在终端滚动记录中。ChatCli 不执行结果、不自动发送或修改历史。模型可能受聊天内容诱导，请人工核实。
