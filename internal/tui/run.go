package tui

import (
	"context"
	"os"
	"os/signal"
	"syscall"
	"time"
)

// Run starts the interactive dashboard, or prints one snapshot when
// opts.Once is set. It returns when the user quits or ctx is cancelled.
func Run(ctx context.Context, opts Options) error {
	if opts.Once || opts.JSON {
		opts.Once = true
		return RunOnce(ctx, opts)
	}
	if opts.Refresh <= 0 {
		opts.Refresh = time.Second
	}

	term, err := newTerminal()
	if err != nil {
		return err
	}
	defer term.Restore()

	collector := NewCollector(opts)
	model := NewModel(opts)
	width, height := term.Size()
	model.SetSize(width, height)

	winch := make(chan os.Signal, 4)
	signal.Notify(winch, syscall.SIGWINCH, syscall.SIGINT, syscall.SIGTERM)
	defer signal.Stop(winch)

	inputCh := make(chan []byte, 8)
	go func() {
		buf := make([]byte, 128)
		for {
			n, readErr := os.Stdin.Read(buf)
			if n > 0 {
				chunk := make([]byte, n)
				copy(chunk, buf[:n])
				select {
				case inputCh <- chunk:
				case <-ctx.Done():
					return
				}
			}
			if readErr != nil {
				close(inputCh)
				return
			}
		}
	}()

	keyCh := make(chan string, 32)
	go func() {
		var pending []byte
		for chunk := range inputCh {
			pending = append(pending, chunk...)
			keys, rest := parseKeys(pending)
			pending = rest
			for _, key := range keys {
				select {
				case keyCh <- key:
				case <-ctx.Done():
					return
				}
			}
		}
		// stdin closed; request a clean exit.
		select {
		case keyCh <- "q":
		case <-ctx.Done():
		}
	}()

	fetchCh := make(chan Data, 1)
	fetch := func() {
		go func() {
			fetchCtx, cancel := context.WithTimeout(ctx, 3*time.Second)
			defer cancel()
			data := collector.Fetch(fetchCtx)
			select {
			case fetchCh <- data:
			case <-ctx.Done():
			}
		}()
	}

	render := func() error {
		return term.Write(model.Render())
	}

	inFlight := false
	forceApply := false
	fetch()
	inFlight = true
	if err := render(); err != nil {
		return err
	}

	ticker := time.NewTicker(opts.Refresh)
	defer ticker.Stop()

	for {
		select {
		case <-ctx.Done():
			return nil
		case sig := <-winch:
			switch sig {
			case syscall.SIGWINCH:
				if w, h := term.Size(); w > 0 && h > 0 {
					model.SetSize(w, h)
				}
				if err := render(); err != nil {
					return err
				}
			case syscall.SIGINT, syscall.SIGTERM:
				return nil
			}
		case key := <-keyCh:
			quit, refresh := model.HandleKey(key)
			if quit {
				return nil
			}
			if refresh && !inFlight {
				inFlight = true
				forceApply = true
				fetch()
			}
			if err := render(); err != nil {
				return err
			}
		case data := <-fetchCh:
			inFlight = false
			if !model.Paused() || forceApply {
				model.Apply(data)
			}
			forceApply = false
			if err := render(); err != nil {
				return err
			}
		case <-ticker.C:
			if !model.Paused() && !inFlight {
				inFlight = true
				fetch()
			}
		}
	}
}

// BuildOnce collects one snapshot and returns it with any collector errors
// recorded in Data (no terminal required).
func BuildOnce(ctx context.Context, opts Options) (Data, error) {
	collector := NewCollector(opts)
	fetchCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	data := collector.Fetch(fetchCtx)
	return data, nil
}
