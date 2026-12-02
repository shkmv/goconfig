package goconfig

import (
	"context"
	"fmt"
	"sync"
)

// Watch passes the initial configuration and each valid update to onChange in
// order. Each value is freshly bound. It returns on cancellation, a watch or
// bind error, or after the initial value if there are no watched sources.
func Watch[T any](ctx context.Context, cfg *Config, onChange func(T)) error {
	snapshots, err := cfg.loadSnapshots(ctx)
	if err != nil {
		return err
	}
	if onChange == nil {
		return fmt.Errorf("configuration watch requires a callback")
	}
	publish := func() error {
		if err := ctx.Err(); err != nil {
			return err
		}
		var target T
		if err := bindSnapshots(snapshots, &target); err != nil {
			return err
		}
		onChange(target)
		return nil
	}
	if err := publish(); err != nil {
		return err
	}

	watchCtx, cancel := context.WithCancel(ctx)
	var watchers sync.WaitGroup
	defer func() {
		cancel()
		watchers.Wait()
	}()

	type update struct {
		source int
		data   map[string]any
		err    error
	}
	updates := make(chan update)
	count := 0
	for i, snapshot := range snapshots {
		if snapshot.watch == nil {
			continue
		}
		count++
		watchers.Add(1)
		go func() {
			defer watchers.Done()
			err := snapshot.watch.WatchFrom(watchCtx, snapshot.revision, func(data map[string]any) error {
				select {
				case updates <- update{source: i, data: data}:
					return nil
				case <-watchCtx.Done():
					return watchCtx.Err()
				}
			})
			if err == nil {
				err = fmt.Errorf("configuration watch closed")
			}
			select {
			case updates <- update{source: i, err: err}:
			case <-watchCtx.Done():
			}
		}()
	}
	if count == 0 {
		return nil
	}
	for {
		select {
		case <-ctx.Done():
			return ctx.Err()
		case next := <-updates:
			if next.err != nil {
				return fmt.Errorf("watching config from %T: %w", snapshots[next.source].watch, next.err)
			}
			snapshots[next.source].data = next.data
			if err := publish(); err != nil {
				return err
			}
		}
	}
}
