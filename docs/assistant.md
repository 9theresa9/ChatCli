# 本地助手与消息事件

`/bot stats` 显示本次进程中收到的收发事件计数。它使用内置扩展注册表，未保存正文、联系人或群组 ID。事件异步投递，繁忙时可能丢弃，结果仅供参考。

可选本地推理目前支持 Linux。由管理员安装可信的 [llama.cpp llama-completion](https://github.com/ggml-org/llama.cpp/blob/master/tools/completion/README.md)，确保程序和各级目录由 root 持有，组和其他用户均不可写。启动 ChatCli 前设置 `CHATCLI_GGUF` 为可信本地模型文件的绝对路径，例如 `export CHATCLI_GGUF=/opt/models/chat.gguf`。不支持此运行环境时命令会给出提示。

- `/ai summary confirm` 生成摘要。
- `/ai todos confirm` 提取待办、负责人和期限。

每次明确确认后，当前会话最近的最多 20 条记录（合计约 8 KiB）经匿名管道以明文交给本机模型进程。请仅在信任程序、模型和当前屏幕时使用。ChatCli 不将正文放入命令行、环境、日志或临时文件，指定离线模式，不自动下载模型。30 秒超时或取消会停止推理。助手没有调用工具、发消息或修改记录的权限。结果可能不准确或受聊天内容诱导，请人工核实。
