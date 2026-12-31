<h1 align="center">ChatCli · 点对点加密聊天</h1>

<p align="center"><b>让朋友在终端中直接聊天，核验彼此设备身份，并加密传输消息。</b></p>
<p align="center"><code>Go 1.26+</code> · <code>Bubble Tea</code> · <code>go-libp2p Noise</code> · Windows / Linux</p>
<p align="center"><a href="#用途">用途</a> · <a href="#功能">功能</a> · <a href="#连接方式">连接方式</a> · <a href="#快速开始">快速开始</a> · <a href="docs/design.md">协议与测试</a></p>

> **开发中** · Linux amd64 已完成本机双进程聊天测试。Windows amd64 和 Linux arm64 已交叉编译，真机与跨设备局域网验收待完成。

## 用途

和朋友在同一个工作室调试程序，想把一段报错发到另一台电脑？两人各开一个终端，面对面核对设备身份，就能直接收发文字，无需搭建聊天服务器。好友簿最多保存 10 台设备，每次与一位好友聊天。

## 功能

| ① 用户操作 → | ② ChatCli 处理 → | ③ 用户看到的结果 |
| :--- | :--- | :--- |
| 双方核对完整 Peer ID，分别输入 `/trust` | 保存信任关系和本地备注，连接时用 Noise 验证设备密钥 | 未信任或身份不符的设备无法聊天 |
| 输入「再跑一次？」并回车 | 通过加密连接发送文字 | 对方看到带备注和小玩偶的消息 |
| 用 `/color 7` 选择外观 | 保存所选颜色，下次连接时分享 | 十种彩色小玩偶可选，关闭颜色仍可凭造型和备注辨认 |
| 输入 `/friends` | 对照好友簿与当前会话 | `+` 标记当前连接的好友 |

## 连接方式

默认只监听本机。在同一局域网内，两端启动时分别加上 `-lan 本机私网IPv4`，例如 `chatcli.exe -lan 192.168.1.24`。网络需允许两端直接通信。可用 `-port 7777` 固定端口。程序不修改防火墙或路由器。

仅支持双方在线的一对一文字聊天，每条最多 4096 个 UTF-8 字节。没有群聊、离线投递、匿名通信、公网穿透或中继。

## 快速开始

安装 Go 1.26 或更新版本，在源码根目录用 Windows CMD 构建。下面两条启动命令分别在两个窗口执行，模拟两台设备。

```bat
go build -trimpath -buildvcs=false -o chatcli.exe .
chatcli.exe -dir "%LOCALAPPDATA%\ChatCli-A"
chatcli.exe -dir "%LOCALAPPDATA%\ChatCli-B"
```

Linux 可用 `go build -trimpath -buildvcs=false -o chatcli .`，分别运行 `./chatcli -dir ~/.config/ChatCli-A` 和 `./chatcli -dir ~/.config/ChatCli-B`。

1. 两边输入 `/status`。当面或用已确认的其他渠道核对 **完整 ID**。颜色和昵称仅供辨认。
2. A 输入 `/trust B的完整ID 小蓝`，B 输入 `/trust A的完整ID 小橙`。替换示例中的 ID，保留空格。
3. 只在 A 输入 `/connect B的完整ADDR`。复制从 `/ip4/` 开始的整串地址。双方显示 `Online` 后发消息。
4. 用 `/disconnect` 断开，`/forget 完整ID` 撤销信任，`/exit` 退出。切换网络或重启后请重新确认地址。

传统 CMD 默认用 ASCII 和无色模式。可加 `-plain` 关闭颜色、`-still` 关闭眨眼，或用 `-line` 切换到简单行模式。请保护设备目录中的私钥，避免录屏和终端日志。

源码导航 · [终端界面](main.go) · [命令与小玩偶](commands.go) · [设备与好友簿](identity.go) · [加密连接](network.go) · [开发与验证](docs/design.md)
