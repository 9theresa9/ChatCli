package ui

import (
	"bytes"
	"context"
	"errors"
	"os/exec"
	"time"

	"github.com/9theresa9/ChatCli/internal/transfer"
)

var errClipboard = errors.New("Clipboard unavailable. Check the local desktop and clipboard format.")

type imageBuffer struct{ data bytes.Buffer }

func (b *imageBuffer) Write(p []byte) (int, error) {
	if len(p) > transfer.Limit-b.data.Len() {
		return 0, errClipboard
	}
	return b.data.Write(p)
}

// Only fixed arguments are permitted. Clipboard contents never go through
// a shell, command arguments, diagnostic output or temporary files.
func runClipboard(tool string, args, env []string, input []byte) ([]byte, error) {
	if tool == "" {
		return nil, errClipboard
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, tool, args...)
	cmd.Env = env
	cmd.WaitDelay = 100 * time.Millisecond
	var out imageBuffer
	if input == nil {
		cmd.Stdout = &out
	} else {
		cmd.Stdin = bytes.NewReader(input)
	}
	if err := cmd.Run(); err != nil || ctx.Err() != nil {
		clear(out.data.Bytes())
		return nil, errClipboard
	}
	return out.data.Bytes(), nil
}
