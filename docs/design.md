# 开发与验证

## 设备和信任

默认目录是 Go 的 UserConfigDir 下的 ChatCli。每个进程应独占一个目录。设备首次启动时生成 Ed25519 密钥，独占创建 device.key，profile.json 保存本地颜色、受信任设备、备注和最近收到消息时的对方颜色。密钥没有额外的口令加密。Unix 新目录权限 0700，新文件 0600。Windows 依赖用户目录 ACL，请使用个人私有目录。不要分享、同步或提交这些文件。

Peer ID 是设备身份标识。请在可信渠道逐字核对后再执行 /trust。短后缀、小玩偶和本地备注不参与认证。密钥遗失、泄露或更换时，双方应删除旧信任并重新核验。程序不写聊天日志，消息仍可能出现在终端回滚区、重定向输出、系统内存或对方设备上。

## 连接和协议

- 地址形如 `/ip4/127.0.0.1/tcp/7777/p2p/<PeerID>`。只接受 IPv4 回环地址，显式配置 LAN 后也接受私网地址。私网地址可能经过 VPN，不能证明位于同一物理网络。
- 在 TCP 上直接调用 go-libp2p 的 Noise Transport。拨号方指定预期 Peer ID，接收方按握手认证的 RemotePeer 核对信任表。只有已信任设备可交换应用问候。未使用完整 libp2p Host、协议协商或流复用，不能直接与任意 libp2p 应用互通。
- 加密流中每帧先写两个字节的大端无符号长度，再写 UTF-8。双方首帧均为 `ChatCli/1/颜色编号`，编号 1 到 10。消息帧为 `十进制序号/正文`，每个方向独立从 1 递增。拒绝乱序、重复序号、空正文、不可打印字符和超过 4096 字节的正文。跨连接无去重，重复输入相同文字会发送两次。
- 最多同时处理 5 个连接任务，仅保留一个聊天会话。拨号和握手有超时，写超时 8 秒，连续 30 分钟未收到帧会断开。每秒窗口超过 20 条会断开。发送队列容量 8，事件队列 32，界面保留最近 120 行。queued 仅表示已入队，断开时可能丢失消息，没有送达回执。双方同时拨号可能需要重试。
- 网络观察者仍能看到地址、流量大小与时间。对端在握手时可以得知设备身份。程序没有独立安全审计。将来若加入中继，应继续在端点间验证身份并加密。群组需要单独的成员管理与密钥协议。

## 复现

在相同 Go 工具链和平台环境下使用锁定的 go.mod 与 go.sum。云端验证环境为 Go 1.27.5、Linux amd64。

```sh
go mod verify
go test ./...
go vet ./...
go test -race ./...
CGO_ENABLED=0 go build -trimpath -buildvcs=false -o ../chatcli .
CGO_ENABLED=0 GOOS=windows GOARCH=amd64 go build -trimpath -buildvcs=false -o ../chatcli.exe .
CGO_ENABLED=0 GOOS=linux GOARCH=arm64 go build -trimpath -buildvcs=false -o ../chatcli-arm64 .
python3 docs/smoke.py ../chatcli
```

以上命令在云端通过。单元测试覆盖帧边界、控制字符、序号、地址范围、好友上限、持久化和无色界面。冒烟测试以独立临时目录运行真实进程，检查未信任拒绝、错误预期身份、中文双向聊天、长度限制、撤销、重启与退出。另用 Linux 伪终端验证默认界面中双方添加信任、连接、中文消息、好友列表、/exit 和 Ctrl+C。

Windows 原生验收请按 README 操作，并分别检查 CMD 与 Windows Terminal 的中文输入、长地址粘贴、颜色和退出后光标恢复。可选执行 `py -3 docs/smoke.py .\chatcli.exe`。跨设备验收需使用两台可互访的设备和各自私网 IPv4，检查未信任时拒绝、双向消息和撤销。交叉编译没有验证以上真机行为。

## 许可

建议公开前由维护者确认 MIT 许可证。目前尚未授予开源许可。
