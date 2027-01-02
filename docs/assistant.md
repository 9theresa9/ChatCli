# AI 助手与消息事件

聊天和离线补发只走局域网，不依赖 AI。默认关闭助手。私聊或群聊中输入 `/ai` 查看目标和确认命令，查看状态不读取聊天正文，也不会调用模型。`/bot stats` 仅统计当前进程收发事件，不保存正文或会话 ID，繁忙时可能漏计。

## 首次使用

在 **启动 ChatCli 的环境** 中指定提供方和模型。已有后台进程时先执行 `chatcli stop`，重新启动才会读取新环境。请用密钥管理器注入对应的密钥变量，不要把密钥写进聊天、命令参数、URL、脚本或仓库。以下示例假设已设置 `DEEPSEEK_API_KEY`，把模型 ID 替换为账号可用的 Chat Completions 模型。

```sh
export CHATCLI_AI_PROVIDER=deepseek
export CHATCLI_AI_MODEL='<模型 ID>'
chatcli
```

进入会话，先用 `/ai` 核对目标。输入 `/ai summary confirm deepseek` 生成摘要，或 `/ai todos confirm deepseek` 提取待办、负责人和期限。交互界面可用 `/ai cancel` 取消，行模式同步等待。请求限时 30 秒，取消不能撤回已发出的数据，也不能保证服务商停止计费。禁用时设置 `CHATCLI_AI_PROVIDER=off` 并重新启动。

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

每次确认只取当前会话最近最多 20 条文本，跳过已撤回的消息，按整条保留最新内容，合计最多 8 KiB。消息中已有的姓名、代码和其他敏感信息不会脱敏。**提供方可以读取明文**，包括通过本机程序转交的云服务。请先取得参与者同意，核实服务商的数据留存政策和费用。希望完全离线时使用可信的离线 llama.cpp 或保持关闭。

ChatCli 不把提示写进日志、命令行、环境或临时文件。第三方程序有自己的权限和数据策略。结果仅在当前界面显示，最长 4096 个 UTF-8 字节，可能留在终端滚动记录中。ChatCli 不执行结果、不自动发送或修改历史。模型可能受聊天内容诱导，请人工核实。
