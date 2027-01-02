# 可选的登录启动与故障恢复

默认不安装服务。启动后台进程不解锁数据库，不会记住口令。电脑重启、任务被杀或后台崩溃后，需要再次运行 `chatcli` 手工解锁。只有解锁之后才可恢复已授权的 Wi-Fi 会话和待发队列。不要同时启用两种方式。

## Linux 用户服务

确认可信二进制位于 `~/.local/bin/chatcli`。先关闭独立会话并运行 `chatcli stop`。将本目录的 [chatcli.service](chatcli.service) 放入 `~/.config/systemd/user/`，在当前用户下运行：

```sh
systemctl --user daemon-reload
systemctl --user enable --now chatcli.service
chatcli status
```

用户登录后启动。异常退出五秒后尝试恢复，一分钟内最多三次启动。正常停止不会重启。使用 `systemctl --user disable --now chatcli.service` 关闭自启。服务使用系统的用户环境，请勿把口令或 API 密钥写入单元文件。

## Windows 任务计划程序

为当前用户创建登录时触发的任务，选择仅在用户登录时运行，不提升权限。程序填写可信的 chatcli.exe 绝对路径，参数单独填写 `_background`。选择已有任务运行时不启动新实例，并按需设置失败后每分钟重试一次，最多三次，取消运行时长限制。登录后用 `chatcli status` 检查。关闭自启时先禁用任务再执行 `chatcli stop`。不要通过任务参数保存口令。
