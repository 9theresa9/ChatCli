# 本机存储检查与恢复演练

`chatcli usage` 只遍历文件元数据，按数据库、消息分片、文件、图片、整理前的数据库副本汇总逻辑字节数。它不解锁聊天，不显示群名、联系人或文件名，也不跟随符号链接。结果不包含导出、配置和临时文件，运行中的数据可能变化。逻辑字节数与磁盘实际占用可能不同。

## 先验证完整备份

在受信任的本地磁盘演练。先停用自动启动，执行 `chatcli stop` 并退出所有独立客户端。指定自定义目录时，在每个子命令前加 `-dir DIR`。以下例子假设只有私聊和第 2 个群，按实际群号逐一检查。备份文件和恢复目录必须尚不存在。

```sh
chatcli check
chatcli check room 2
chatcli backup chatcli-drill.enc
chatcli -dir ./drill restore chatcli-drill.enc
chatcli -dir ./drill check
chatcli -dir ./drill check room 2
chatcli -dir ./drill usage
```

备份口令和每个数据库的口令独立，均在终端遮蔽输入。任一步失败就停下，保留原目录和备份。恢复到新目录后核对各库均能解锁和校验，不启动联网聊天。恢复副本拥有与原设备相同的身份和待发消息，切勿并行使用。备份不包括明文导出和整理前的单库副本。更多边界见[本机安全](security.md)。

## 离线整理

建议先在恢复副本上验证。仅支持具备可靠文件锁、硬链接、目录同步和原子重命名的 Linux 本地文件系统。不要在网络盘、共享目录或同步盘上操作。保留足够空间同时存放原库、临时新库和原库独立副本。操作期间不要启动其他进程访问该目录。

```sh
chatcli -dir ./drill compact
chatcli -dir ./drill compact room 2
chatcli -dir ./drill check
chatcli -dir ./drill check room 2
chatcli -dir ./drill usage
```

`compact` 选择私聊，`compact room N` 选择第 1–99 个群。命令取得独占锁，认证原库和引用的分片，重新排列 bbolt 页面，检查新库结构并逐条比较密文。与原库同目录的 `private.db.precompact` 或 `room.db.precompact` 是独立的加密原库副本，已存在时拒绝覆盖。副本落盘后原子替换数据库。消息、附件的 `.enc` 分片保持原样。整理不会清除旧备份里的记录，不保证缩小文件，也不提供安全擦除。原库副本仍占磁盘空间，保留期间需按原库保护。

若出现错误，尤其是断电或最后的目录同步失败，先保持离线，保留全部文件并对当前库运行 `check`。替换可能已完成。仅当整理后尚无新写入，且配套分片未变化时，才能在独立副本里移走待核查的数据库，将 `.precompact` 文件复制为原数据库名，权限设为仅当前用户可读写，再运行 `check`。不要覆盖现有库，也不要混用不同时点的数据库与分片。若已有新写入，先保存整套现状，再从完整备份恢复到另一新目录评估数据差异。

## 可选性能基准

仅在有充足磁盘和时间的专用测试机手动运行。每项各自构造一百万条签名加密群消息，夹具构造不计入耗时。删除基准测量已有动作索引时删除不同位置的一条消息，群同步基准测量按游标生成一页，均不连接真实设备或计入网络耗时。

```sh
CHATCLI_MILLION=1 go test ./internal/chat -run '^$' -bench '^BenchmarkMillionRoom(Delete|SyncPage)$' -benchmem -benchtime=100x -timeout 2h
```
