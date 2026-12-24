package neuro

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"sync"
	"time"
)

const (
	windowCleanupTimeout = 2 * time.Second
	errWindowEnded       = "Action failed. This action window has ended."
)

// - Force.Query is empty, the window only registers its actions and waits.
// - ManualForceOnly true: wait for Window.Force
// - ForceAfter >= 0: force after time;
// - Force.ActionNames is ignored. The window fills it from Actions.
type WindowOptions struct {
	Actions         []Action
	Force           ForceOptions
	ForceAfter      time.Duration
	ManualForceOnly bool
}

// ActionWindow registers a temporary set of actions for one decision.
// A successful action ends the window and unregisters those actions.
// Failed validation leaves the window open.
type ActionWindow struct {
	client *Client
	names  []string
	force  ForceOptions

	mu           sync.Mutex
	ended        bool
	successEnded bool
	forced       bool
	timer        *time.Timer
	stopCtx      func() bool
	stopClose    func() bool

	done     chan struct{}
	doneOnce sync.Once
}

// OpenActionWindow registers opts.Actions and optionally forces a choice.
// The window ends when an action succeeds, ctx is cancelled, End is called,
// or the client shuts down.
func (c *Client) OpenActionWindow(ctx context.Context, opts WindowOptions) (*ActionWindow, error) {
	if ctx == nil {
		return nil, errors.New("neuro: context must not be nil")
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if len(opts.Actions) == 0 {
		return nil, errors.New("neuro: action window: at least one action is required")
	}
	if opts.ForceAfter < 0 {
		return nil, errors.New("neuro: action window: ForceAfter must not be negative")
	}

	names := make([]string, len(opts.Actions))
	seen := make(map[string]struct{}, len(opts.Actions))
	for i, a := range opts.Actions {
		if strings.TrimSpace(a.Name) == "" {
			return nil, fmt.Errorf("neuro: action window: action at index %d has an empty name", i)
		}
		if a.Handle == nil {
			return nil, fmt.Errorf("neuro: action window: action %q has no Handle func", a.Name)
		}
		if _, dup := seen[a.Name]; dup {
			return nil, fmt.Errorf("neuro: action window: duplicate action name %q", a.Name)
		}
		seen[a.Name] = struct{}{}
		names[i] = a.Name
	}

	force := opts.Force
	force.ActionNames = append([]string(nil), names...)

	w := &ActionWindow{
		client: c,
		names:  names,
		force:  force,
		done:   make(chan struct{}),
	}

	wrapped := make([]Action, len(opts.Actions))
	for i, a := range opts.Actions {
		orig := a.Handle
		wrapped[i] = a
		wrapped[i].Handle = func(ctx context.Context, data json.RawMessage) (Result, func()) {
			res, execute := orig(ctx, data)
			if !res.Success {
				return res, execute
			}
			if !w.finishSuccess() {
				return Failure(errWindowEnded), nil
			}
			return res, execute
		}
	}

	if err := c.RegisterActions(ctx, wrapped); err != nil {
		unregCtx, cancel := context.WithTimeout(context.Background(), windowCleanupTimeout)
		_ = c.UnregisterActions(unregCtx, names)
		cancel()
		return nil, err
	}

	w.stopCtx = context.AfterFunc(ctx, func() { _ = w.End() })
	w.stopClose = context.AfterFunc(c.loopCtx, func() { _ = w.End() })

	if strings.TrimSpace(force.Query) != "" && !opts.ManualForceOnly {
		if opts.ForceAfter == 0 {
			if err := w.Force(); err != nil {
				w.mu.Lock()
				answered := w.successEnded
				w.mu.Unlock()

				if answered {
					return w, nil
				}
				_ = w.End()
				return nil, err
			}
		} else {
			w.mu.Lock()
			if !w.ended {
				w.timer = time.AfterFunc(opts.ForceAfter, func() {
					if err := w.Force(); err != nil {
						c.reportError(err)
					}
				})
			}
			w.mu.Unlock()
		}
	}

	return w, nil
}

func (w *ActionWindow) Done() <-chan struct{} {
	return w.done
}

// Force sends an actions/force for this window. It may be called once.
// After a reconnect it is sent again, even if Force returned an error,
// as long as this window is still open and was the last one forced.
func (w *ActionWindow) Force() error {
	w.mu.Lock()
	if w.ended {
		w.mu.Unlock()
		return errors.New("neuro: action window: cannot force after the window has ended")
	}
	if w.forced {
		w.mu.Unlock()
		return errors.New("neuro: action window: force already sent")
	}
	if strings.TrimSpace(w.force.Query) == "" {
		w.mu.Unlock()
		return errors.New("neuro: action window: force query must not be empty")
	}
	w.forced = true
	if w.timer != nil {
		w.timer.Stop()
		w.timer = nil
	}
	w.client.forcedWindow.Store(w)
	w.mu.Unlock()

	return w.client.ForceActions(w.client.loopCtx, w.force)
}

func (c *Client) reforce(ctx context.Context) error {
	w := c.forcedWindow.Load()
	if w == nil {
		return nil
	}
	return c.ForceActions(ctx, w.force)
}

// End unregisters the window's actions and closes Done. Safe to call more than once.
func (w *ActionWindow) End() error {
	_, err := w.claim(false)
	return err
}

func (w *ActionWindow) finishSuccess() bool {
	claimed, err := w.claim(true)
	if err != nil {
		w.client.reportError(err)
	}
	return claimed
}

func (w *ActionWindow) claim(fromSuccess bool) (bool, error) {
	w.mu.Lock()
	if w.ended {
		ok := fromSuccess && w.successEnded
		w.mu.Unlock()
		return ok, nil
	}
	w.ended = true
	w.successEnded = fromSuccess
	if w.timer != nil {
		w.timer.Stop()
		w.timer = nil
	}
	stopCtx := w.stopCtx
	stopClose := w.stopClose
	w.mu.Unlock()

	if stopCtx != nil {
		stopCtx()
	}
	if stopClose != nil {
		stopClose()
	}

	w.client.forcedWindow.CompareAndSwap(w, nil)
	var err error
	if w.client.loopCtx.Err() == nil {
		ctx, cancel := context.WithTimeout(context.Background(), windowCleanupTimeout)
		err = w.client.UnregisterActions(ctx, w.names)
		cancel()
	}

	w.doneOnce.Do(func() { close(w.done) })
	return true, err
}
