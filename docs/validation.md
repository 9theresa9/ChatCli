# 云端合成数据验证

环境为 Linux amd64，Go 1.27.5。命令和代码路径见 [review.md](review.md)。仅使用隔离临时目录。测试进程之间可能有资源争用，以下为观测值，不作硬件或网络速度承诺。

## 历史恢复

逐条用真实测试身份签名 1,000,001 条短消息，含时间、一个收件人的授权快照和作者序号。每 1000 条一次事务准备数据，末批 1 条，建库 142.54 秒。目录逻辑大小 922,365,051 字节，其中 room.db 579,575,808 字节。三次关库再打开，不清系统文件缓存。以下均为毫秒。

| 操作 | 第一次 | 第二次 | 第三次 | 中位数 |
|---|---:|---:|---:|---:|
| 解锁 |185.46|111.19|138.92|138.92|
| 最近 50 条 |11.28|7.04|10.77|10.77|
| 上一页 |11.03|8.21|9.39|9.39|
| 截至第 500,000 条的 50 条 |9.56|8.41|8.78|8.78|
| 最早 50 条 |12.95|8.27|7.79|8.27|

末轮再用正常发送入口追加一条，签名和提交合计 1.13 毫秒。每轮读取后主动 GC 的 Go 堆为 607,248 至 610,672 字节，未计 mmap、文件缓存或峰值。口令派生仍使用 64 MiB 的 Argon2id。同步测试在游标 49,999、999,997、1,000,000、1,000,001 处调用生产分页函数，重放后计数不变。未测百万条真实网络收发。

另一个纯存储样本使用 1,000,001 条合成短记录，无作者签名或收件人。建库 18.07 秒，单次解锁 892.26 毫秒，最近 50 条 2.35 毫秒，上一页 1.72 毫秒，追加 0.46 毫秒。该次与其他测试并行，不能用来推算验签耗时。

## 入口耗时

同一云端 80×24 PTY、独立进程、短中文测试消息，原版本地 b13ff4b 和新版各三次取中位数。新版解锁含确认默认 50 条。单位为毫秒。

| 记录数 | 首页进入群口令页，旧 → 新 | 输入口令至网络选择，旧 → 新 | 新版显示首屏 | 新版翻历史 | 新版返回最新 |
|---|---:|---:|---:|---:|---:|
| 100 |531.1 → 15.2|477.6 → 510.6|18.3|16.5|15.8|
| 5,000 |527.7 → 12.8|1001.4 → 601.9|19.2|17.0|16.1|

首页到群页复用同一个 Bubble Tea 程序，免去一次终端退出等待。最终退出仍可能等约半秒排空终端回复。没有降低口令成本。旧版解锁时已经把全部明文读入内存，新版冷页切换另需解密和验签。直接调用库的 5,000 条样本重开中位数从约 696 毫秒降至 376 毫秒，交替访问末尾和中段从约 5 微秒升至 23.29 毫秒。小库和反复跳转不会全部变快。

## 验收边界

- Go 覆盖错误口令、归档截断、事务中途失败再追加、密文页重放、消息乱序去重、未授权设备、换钥、取消、撤销、三端重启及十端互发。私聊回环发现测试在两边都未选联系人时补发，检查未读和 Delivered。群聊测试检查后来加入的成员不计入旧消息的分母。
- Linux 真实进程检查中英文文字、错误设备拒绝、离线附件快照、显式导出、手动回执、旧库升级和历史选择。三端 PTY 使用 256 KiB 二进制文件，一端接收一端拒绝，重启后导出并逐字节核对。未使用真实个人数据。
- 故障注入覆盖事务返回错误及截断，未实际填满磁盘或断电。未验证物理 Wi-Fi、Windows 真机、系统输入法候选或 Linux arm64 实机。跨平台构建仅验证编译。

## 图片校验回归

- `TestPictureGate` 覆盖有效 PNG、JPG、JPEG、GIF 和普通附件，拒绝损坏、截断、格式不符、单边超限和总像素超限的图片。`TestRejectIncomingInvalidPicture` 验证摘要正确但解码失败的内容不能保存。`TestLegacyPictureOffer` 验证旧队列中被归为普通附件的图片不再自动邀请，旧档案不删除。
- `docs/smoke.py` 和 `docs/room_smoke.py` 均使用标准 PNG 合成样本。两进程私聊与三终端群聊均验证无效图片不能确认发送、有效图片归入双方 Pictures 密文目录、重启后终端显示像素、导出内容逐字节相同。群聊另验证拒收方没有图片副本。
- 上述结果来自 Linux 回环。没有复现 Windows 上的文件读取长度差异，程序只校验操作系统正常读取的原始内容。

## 头像跨页面回归

`go test -run TestDetailedPortraitOnHome ./internal/ui` 比较 80×24 和 122×30 预览、保存、展开三种状态的完整像素行。精细图占 30 列、16 行，选择器在高度不足时先收紧间隔，无法容纳才回退小图。

在 Linux 安装 Python pexpect、Node 和可通过 NODE_PATH 加载的 @xterm/xterm 6.0.0 后，执行 `python3 docs/avatar_smoke.py ../chatcli`。可附加一个输出目录记录合成测试会话的终端单元格。脚本运行真实程序，依次检查十种造型的原色、换色、保存、重启、菜单、缩放和 32×10 纯文本。用 xterm.js 解释增量输出，比较头像块位置、字符及前景背景色，按黑底将默认背景与调色板黑色视为相同。字体与真实 Windows Terminal 仍需实机核对。

### Esc 和消息颜色

Linux 使用独立测试目录运行 `python3 docs/escape_smoke.py ../chatcli`，依赖 pexpect 和 pyte。检查连续返回、口令遮挡与取消、空草稿、私聊和群聊双端颜色、成员移除取消、换色和重启。与其它本机发现测试串行执行。`docs/menu_smoke.py` 另测核验、等待和文件预览的 Esc。`go test ./internal/chat -run 'TestMail|TestMessageColors'` 检查旧消息、离线队列和非法颜色。Windows Terminal、Console Host 键盘事件需用原生窗口复核。

## 可信网络与可选信箱的隔离测试

在 Linux 临时目录使用合成身份。Python 脚本需要 pyte、pexpect 和 openssl。不要同时运行多个占用相同回环发现端口的测试。

```sh
go test ./...
go vet ./...
go test -race ./internal/network ./internal/mailbox
go test -race ./internal/chat -run 'TestRememberedP2P|TestExplicitMailbox|TestHosted|TestContactsOfflineRestart'
go test ./internal/mailbox -bench BenchmarkEnvelope -benchtime=8x -run '^$'
go build -o ../chatcli .
go build -o ../mailbox-lab ./cmd/mailbox-lab
python3 docs/offline_smoke.py ../chatcli
python3 docs/mailbox_smoke.py ../chatcli ../mailbox-lab
```

TestRememberedP2P 替换系统接入点匹配及组播绑定，实际解锁、读取加密权限、回环 UDP 发现、Noise 重连、补发、换网暂停和撤销。TestLostReplyRestartExpiry 在入库后断开 HTTP 响应，重启服务后用新密文重试，检查原件唯一及正文一致，并将清理时钟推进到期限。TestHostedExpiryKeepsLocal 检查本机重启仍可直发。PTY 测试让发送端退出、删除合成原件并重启信箱，随后接收方确认下载、导出 PNG 和 512 KiB 随机文件，逐字节核对。未验证真实双机 Wi-Fi、Windows 权限或长时间部署。

Linux amd64 EPYC 7763 单次样本，8 次迭代均值。密封、签名、验签和解密文字约 0.82 ms，512 KiB 约 5.70 ms，8 MiB 约 71.98 ms。每次累计分配约 5.2 KB、1.07 MB、16.79 MB。不含网络、JSON 请求封装、磁盘、UI 或轮询等待，不能推算端到端吞吐和峰值内存。

## 桌面后台

在 Linux 隔离配置目录使用 pexpect、pyte 和真实回环私聊。测试程序文件名需为 chatcli。可在脚本末尾追加旧版二进制绝对路径作为另一端。不要与其他占用固定回环发现端口的用例同时运行。

```sh
go build -o ../chatcli .
python3 docs/desktop_smoke.py ../chatcli
go test -race ./internal/desktop ./internal/ui
go test -race ./internal/history -run TestCheckPassWhileUnlocked
go test -race ./internal/chat -run 'TestRememberedP2P|TestContactsOfflineRestart'
```

覆盖六个并发启动、第二个窗口拒绝、工作目录隔离、手动 Noise 连接、终端消失后收件、待发时脱离后由旧端回连收取、重附口令失败、锁定、停止、重开记录。Windows 实机需另查命名管道权限、终端关闭和 VS Code 整体退出后的 `chatcli status` 与跨设备 Wi-Fi 补送。交叉构建不覆盖这些行为。
