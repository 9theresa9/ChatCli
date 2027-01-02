package ai

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	"github.com/9theresa9/ChatCli/internal/trustedexec"
)

type process struct {
	exe, gguf string
}

func localBackend(name string) (Backend, error) {
	tool := "chatcli-ai"
	var model string
	if name == "llama" {
		tool = "llama-completion"
		model = os.Getenv("CHATCLI_GGUF")
		if !filepath.IsAbs(model) || !strings.EqualFold(filepath.Ext(model), ".gguf") {
			return Backend{}, errors.New("Set CHATCLI_GGUF to an absolute local GGUF model path.")
		}
		if info, err := os.Lstat(model); err != nil || !info.Mode().IsRegular() {
			return Backend{}, errors.New("Local GGUF model unavailable.")
		}
	}
	exe := trustedexec.LookPath(tool, "/usr/bin/"+tool)
	if exe == "" || !token(exe, 512) {
		return Backend{}, errors.New("Install a trusted Linux " + tool + " executable.")
	}
	return Backend{Name: name, Target: exe, Provider: process{exe, model}, route: model}, nil
}

// Keep the prompt on stdin. Only the opt-in adapter may use the user's
// login directory. Never inherit provider keys, model overrides or proxies.
func (p process) command(ctx context.Context, prompt Prompt) *exec.Cmd {
	var args []string
	home := os.Getenv("HOME")
	if p.gguf != "" {
		args = []string{"--offline", "--model", p.gguf, "--file", "/dev/stdin", "--no-escape", "--no-display-prompt", "--no-conversation", "--color", "off", "--threads", "2", "--ctx-size", "4096", "--n-predict", "256"}
		home = "/dev/null"
	}
	cmd := exec.CommandContext(ctx, p.exe, args...)
	cmd.Dir = "/"
	cmd.Env = []string{"PATH=/usr/bin:/bin", "HOME=" + home, "LANG=C.UTF-8"}
	cmd.Stdin = strings.NewReader(prompt.Instruction + "\n" + prompt.Transcript + "\nAnswer:")
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	cmd.Cancel = func() error {
		err := syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL)
		if err == syscall.ESRCH {
			return os.ErrProcessDone
		}
		return err
	}
	cmd.WaitDelay = time.Second
	return cmd
}

func (p process) Complete(ctx context.Context, prompt Prompt) (string, error) {
	cmd := p.command(ctx, prompt)
	var out output
	cmd.Stdout = &out
	err := cmd.Run()
	// A writer error can also make the child exit with a broken pipe.
	if out.tooLong {
		return "", ErrResponse
	}
	if err != nil {
		return "", ErrUnavailable
	}
	return out.String(), nil
}

type output struct {
	strings.Builder
	tooLong bool
}

func (out *output) Write(b []byte) (int, error) {
	if len(b) > 8192-out.Len() {
		out.tooLong = true
		return 0, ErrResponse
	}
	return out.Builder.Write(b)
}
