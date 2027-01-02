# Go 审阅导航

路径相对 `internal/`。主入口仍是根目录 `main.go`。可先按入口定位会话归属，再查看消息、群聊与文件的事务。

## 后台与终端

- `desktop/command.go` 的 `Run` 解析配置根目录；`connect` 只在本机端点不存在时启动同一程序。进程工作目录固定在用户数据目录。Windows 使用当前用户 SID 的本机管道和进程令牌校验。Linux 使用个人目录里的 FIFO 和内核记录锁。端点检查失败就停止，不尝试 TCP。
- `desktop/service.go` 的 `handle` 用独占锁保护交互窗口。控制请求可并发，状态只读原子标记。`desktop/display.go` 的 `terminal` 独占真实终端；后台的 `page` 只处理事件和输出画面，连接断开取消本次显示。检查尺寸、粘贴、光标和切页时先看 `display.show`。
- `ui.Session.Attach` 重新附着时先走口令页。`history.Store.CheckPass` 复制密钥封装后退出读事务，再运行原 Argon2id 和认证解密。通过前不创建带联系人和聊天内容的页面。只有前台会话中完整可见的消息行可自动标为已读，详见 `ui/read.go`。
- `chat.Client.Detach` 取消未完成的配对授权和未确认附件预览，保留私聊连接和持久队列。退出界面时仅显式允许后台的群保留在 Session，其他群与模拟会话关闭。停机时服务取消窗口，等待独占锁，再调用 `Session.Close`、`Client.Shutdown`，关闭私聊库后才确认。锁定后不保留私聊客户端引用。

## 私聊输入与落盘

- `ui/terminal.go` 中 `Session` 持有后台客户端。选 Wi-Fi 后只在选定网卡发现，Esc 保留收件，首页 `/lock` 关闭私聊。首页 Private chat 和 `/chats` 经 `Config.ContactsOnly` 在回环地址打开已有私聊库，复用已开启的后台会话。模拟身份不写私聊库。
- `ui/inbox.go` 的 `privateCommand` 固定最后一次列出的设备 ID，避免排序变化选错人。`chat/client.go` 的 `Send` 捕获当前目标、名字、随机 ID 与发送时间。`chat/private.go` 的 `persist` 在同一事务写密文引用、按方向及设备隔离的去重键、队列位置及计数。重复 ID 必须对应相同内容。
- `history/archive.go` 的 `Store.Update` 在 bbolt 提交前同步并关闭分片。目录按本地首次写入日期分类，文字按约 16 MiB 分片。事务失败不会发布新引用，可能留下无引用密文。重开后发现尾部多出字节会另开分片，短文件会报错。目录暴露日期、方向、类别、大小和访问痕迹。备份要同时保留索引库和 data，不能只拷贝数据库。

## 重连与回执

- `chat/inbox.go` 的 `reconnect` 只拨已验证的候选。经 `network/transport.go` 的 `Authenticate` 核对实际身份，`chat/pairing.go` 的 `activate` 在客户端锁内复核许可并安装唯一会话。连接表与当前查看对象分开。关闭时停止发现和监听，关闭连接，等待会话退出再关库。
- `chat/mail.go` 的 `mailLoop` 用 `network.Round` 交换队头。只有接收事务成功后才回复 Delivered。`applyAck` 只对当前身份及匹配 ID 推进队列。断线可重试，Read 不回退。可见行或显式命令触发已读，回执进入持久队列。回执代表已认证设备的声明，无法证明人眼看过。老客户端不产生新回执。
- `chat/contacts.go` 的 `Forget` 撤销自动连接，作废待发队列并关闭会话。按 ID 隔离历史，不会把旧消息改投给同名新密钥。私聊历史口令同时保护设备私钥，好友配置保留明文。迁移与备份见[本地安全与维护](security.md)。无法抵御已控制本机、回滚完整目录、对端自行复制等情况。

## 群消息

`ui/room.go` → `chat/room.go` 的 `Send`、`record` → `history/index.go` 的 `AppendBatch`。UTC 时间随文字签名，旧客户端仍可验签。成员版本、作者、序号和签名确定消息身份。`chat/receipts.go` 的 `track` 与记录一起提交接收名单或待回执。`chat/mesh.go` 的 `page`、`ingest` 在当前成员连接交换有界页面，回执只发给作者，按签名摘要、序号、身份和加入版本核对。群锁保护名单、同步位置和窗口，网络等待在锁外。详见 [rooms.md](rooms.md)。

## 附件链路

`transfer/view.go` 的 `decodePicture` 从文件起始位置用 Go 标准库检查格式、尺寸和实际解码结果。PNG、JPG、JPEG、GIF 校验失败会终止操作。发送时在后台读取快照后校验，接收时在校验摘要后独立检查，均在 Hub 锁外完成。确认和归档不再解码，预览复用本次解码结果。旧队列中归入 Files 的图片不会自动重发，旧记录保留。普通附件不走图片解码。

`ui/files.go` 接受路径 → `transfer/hub.go` 的 `Prepare` 后台读取 → `Confirm` 归档 → `transfer/outbox.go` 恢复私聊邀请。每个联系人一个任务，群聊一个任务。先确认邀请再分块，经偏移、长度和 SHA-256 检查后保存。接收方写入时释放 Hub 锁，进入保存阶段后不再允许取消。私聊中断后从头邀请，已保存或拒绝的邀请按 ID 回复原结果。群附件不进补齐队列。`transfer/catalog.go` 的 `Catalog` 负责浏览、内存预览和显式导出，导出的普通文件请自行保护。

## 验证

在仓库根目录执行。Go 测试可按默认方式并行运行各包。UI 配对测试直接提供候选设备，私聊与群聊集成测试分别使用独立的回环发现组，直接绑定系统分配的 UDP 端口并交换真实公告。PTY 脚本和本机模拟会话仍使用默认端口，运行时请避免冲突。测试数据来自独立临时目录。

```sh
go mod verify
go vet ./...
go test -count=1 ./...
go test -race -count=1 ./...
CGO_ENABLED=0 go build -trimpath -buildvcs=false -o ../chatcli .
# 以下 PTY 脚本需 Linux、pexpect 和 pyte
CHATCLI_TEST_HOME=1 python3 docs/smoke.py ../chatcli
python3 docs/slash_smoke.py ../chatcli
python3 docs/menu_smoke.py ../chatcli
python3 docs/room_smoke.py ../chatcli
python3 docs/restore_smoke.py ../chatcli ../old-chatcli
CHATCLI_MILLION=1 go test -p 1 -timeout 15m -count=1 -v -run TestMillion ./internal/chat ./internal/history
CHATCLI_BENCH_BINARY="$(realpath ../chatcli)" go test -count=1 -v -run TestHistoryTiming ./internal/chat
```

### 离线联系人

`ui/contacts.go` 中 `contactsKey` 按屏幕上的设备 ID 调用 `Client.SelectPeer`，由会话层检查是否已验证。打开列表时按最近会话排序，列表停留期间只按 ID 更新状态，避免新消息改变回车的对象。名单从本机解锁后的 `Client.Chats` 读取，不依赖发现广播。

按 F2 选定网卡后，`Client.EnableWiFi` 在原会话上启用监听和发现。只有二者都成功才替换回环监听，失败保留待发队列。不会为了重连缓存口令。`Client.reconnect` 仍检查设备身份，按原有收件、去重和回执流程确认送达。

执行 `python3 docs/offline_smoke.py ../chatcli` 复测首页、离线发送和重启。运行 `go test -race ./internal/chat -run TestContactsOfflineRestart` 验证双端从回环监听切换至回环发现、重启和补发。跨机 Wi-Fi 另测。

### 可信 Wi-Fi 和局域网代存

- `internal/ui/inbox.go` 的 `privateCommand` 处理授权。看 `internal/chat/trusted.go` 的 `restoreNetwork`、`joinTrusted` 和 `internal/network/trusted.go` 的 `permitted`。网络授权只影响发现和监听。最终会话资格仍由 `pairing.go` 的 `approvedLocked` 决定。
- `internal/chat/office.go` 的 `negotiate` 从认证直连协商代存设备与收件公钥。订阅取消由 office 锁保护，dispatch 拿快照后释放锁再收发。锁定时先取消请求，再等工作协程退出，最后关闭历史库。
- `internal/chat/hosted.go` 的 `syncMailbox` 处理待发和签名回执。收件走 `receiveLetter` → `persist` 或 `internal/transfer/mailbox.go` 的 `MailOffer`、`MailReceive`。检查 `internal/mailbox/link.go` 分片限额、`spool.go` 的事务级双向授权与容量限制，以及 `crypto.go` 的签名与解密顺序。
