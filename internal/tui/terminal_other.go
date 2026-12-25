//go:build !linux

package tui

import "errors"

type terminal struct{}

func newTerminal() (*terminal, error) {
	return nil, errors.New("interactive TUI is supported on Linux only; use --once for a non-interactive snapshot")
}

func (t *terminal) Size() (int, int)   { return 100, 30 }
func (t *terminal) Write(string) error { return nil }
func (t *terminal) Restore()           {}
