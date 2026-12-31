<h1 align="center">ChatCli · 同 Wi-Fi 终端聊天</h1>

<p align="center"><b>两台电脑连上同一个局域网，核对设备身份后，就能直接加密聊天。</b></p>
<p align="center"><code>Go 1.26+</code> · <code>Bubble Tea</code> · <code>go-libp2p Noise</code> · Windows / Linux</p>
<p align="center"><a href="#同一局域网">同一局域网</a> · <a href="#本机模拟">本机模拟</a> · <a href="#连接不上">连接不上</a> · <a href="docs/design.md">构建与测试</a></p>

想把一段报错发给旁边的同事？双方各开一个终端即可，无需注册账号或搭建服务器。好友簿能保存 10 台设备，每次与一位好友实时聊天。

| ① 选择网卡 | ② 核验身份 | ③ 开始聊天 |
| :--- | :--- | :--- |
| 从本机列表选 Wi-Fi 私网地址 | 当面核对完整 Peer ID，双方分别信任 | 一人发起连接，双方看到 `Online` 后输入文字 |
| `/lan` 查看候选地址 | `/status` 查看 ID，`/trust` 添加好友 | `/addr` 显示可复制地址，`/connect` 连接 |

## 同一局域网

Windows 在 CMD 中运行 `chatcli.exe`，Linux 运行 `./chatcli`。从源码构建可用 `go build -trimpath -buildvcs=false -o chatcli.exe .`，Linux 将输出名改为 `chatcli`。

1. **各选自己的网卡。** 默认仅本机模拟。输入 `/lan` 查看本机网卡，按列表输入命令，例如 `/lan 192.168.1.24`。只输入命令和本机地址，别照抄示例或对方的 IP。看到 `Wi-Fi / LAN` 后继续。
2. **双方核对。** 各自用 `/status` 查看 ID，当面逐字核对完整 ID 后，A 输入 `/trust B的完整ID 小蓝`，B 输入 `/trust A的完整ID 小橙`。把占位文字换成实际 ID。备注和十色小玩偶只用于辨认。
3. **一人连接。** B 输入 `/addr`，将从 `/ip4/` 开始的整串地址交给 A。A 输入 `/connect B的整串地址`。连接成功后按回车发送，每条最多 4096 个 UTF-8 字节。

`/friends` 查看好友，`+` 表示已连接。用 `/color 1` 至 `/color 10` 选小玩偶。用 `/disconnect` 断开，`/local` 返回仅本机模式，`/forget 完整ID` 撤销信任，`/exit` 退出。

## 本机模拟

在同一台电脑打开两个 CMD 窗口，分别运行以下命令。跳过选网卡，从核对 ID 开始。两窗口要用不同的设备目录，请勿分享目录中的私钥。

```bat
chatcli.exe -dir "%LOCALAPPDATA%\ChatCli-A"
chatcli.exe -dir "%LOCALAPPDATA%\ChatCli-B"
```

## 连接不上

- 找不到网卡时，在系统 Wi-Fi 设置查看本机私网 IPv4，再输入 `/lan 本机IPv4`。多网卡时留意 VPN 和虚拟网卡。
- 确认双方都已切到局域网模式，并已互相信任。切换网卡或重启后重新复制 `/addr`。访客 Wi-Fi 可能禁止设备互访。程序不会修改防火墙。
- 传统 CMD 默认使用无色模式。可加 `-plain` 关闭颜色，`-still` 关闭动画，`-line` 使用行模式。

**开发中** · 新版已在 Linux 本机双进程测试并完成 Windows amd64 交叉编译。新版 Windows 运行及两台电脑同 Wi-Fi 互联仍待验证。
