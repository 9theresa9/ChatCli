//go:build !linux

package ai

import "errors"

func localBackend(string) (Backend, error) {
	return Backend{}, errors.New("Local process providers require Linux. Try Ollama.")
}
