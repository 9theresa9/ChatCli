# 手动检查版本

在终端运行 `chatcli update-check`，查看 GitHub 上的最新正式版本。此命令不接受参数，不需要解锁聊天库或启动后台进程。日常启动、聊天和退出不会自动检查版本。检查不会下载发布附件、安装程序或改写本地设置。

执行命令会向 `https://api.github.com/repos/9theresa9/ChatCli/releases/latest` 发起一次 HTTPS GET。GitHub 可看到出口 IP、访问时间及固定的客户端标识。请求不包含令牌、版本号、设备 ID、聊天记录或配置。程序使用系统信任根校验 TLS，绕过环境代理，不跟随重定向。总时限为 6 秒，响应正文上限为 256 KiB。无法直连、达到限流或响应无效时，检查失败不会影响聊天。

版本格式为 `v主版本.次版本.补丁版本`，例如 `v1.10.0`。每段为 1 至 9 位十进制数，不允许多余的前导零。未标注版本的本地构建只显示最新正式版，不做高低比较。没有公开发布时会给出提示。

自行构建可使用 `go build -ldflags "-X main.version=v1.2.3" .` 写入版本。此标记仅供比较，不能用于验证二进制来源。请从可信的发布页手动获取更新并核对校验和。

## 核验发布来源

正式版从仓库的 [Releases](https://github.com/9theresa9/ChatCli/releases) 获取。从启用构建证明的版本开始，发布工作流为四个二进制文件及校验和生成 [GitHub 构建证明](https://docs.github.com/en/actions/how-tos/secure-your-work/use-artifact-attestations/use-artifact-attestations)。先安装并登录可信的 GitHub CLI，用实际下载的版本替换下列示例版本号。

```sh
gh attestation verify chatcli-linux-amd64 --repo 9theresa9/ChatCli --signer-workflow 9theresa9/ChatCli/.github/workflows/release.yml --source-ref refs/tags/v1.2.3
```

用 Windows 版时将文件名改为相应的 .exe。检查返回的来源、版本标签和工作流，核验失败时停止安装。完整参数见 [gh attestation verify](https://cli.github.com/manual/gh_attestation_verify)。校验和可以检查文件是否一致，来源仍需单独验证。手工运行的候选构建仅作为工作流附件供测试，不发布版本或签发正式版证明。
