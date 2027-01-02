package ui

import "github.com/9theresa9/ChatCli/internal/trustedexec"

func completionPath() string {
	return trustedexec.LookPath("llama-completion", "/usr/bin/llama-completion")
}
