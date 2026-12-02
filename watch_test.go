package goconfig

import (
	"context"
	"errors"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/shkmv/goconfig/sources"
)

type watchFixture struct {
	data    map[string]any
	changes []map[string]any
	err     error
	started []int64
	closed  bool
}

func (s *watchFixture) Load() (map[string]any, error) { return s.data, nil }
func (s *watchFixture) LoadSnapshot(context.Context) (map[string]any, int64, error) {
	return s.data, 13, nil
}
func (s *watchFixture) WatchFrom(_ context.Context, rev int64, update func(map[string]any) error) error {
	s.started = append(s.started, rev)
	for _, data := range s.changes {
		if err := update(data); err != nil {
			return err
		}
	}
	return s.err
}
func (s *watchFixture) Close() error {
	s.closed = true
	return nil
}

func TestWatchPreservesPrecedenceAndRejectsInvalidUpdates(t *testing.T) {
	type config struct {
		Port    int    `config:"port"`
		Timeout int    `config:"timeout"`
		Token   string `config:"token"`
		Name    string `config:"name"`
	}
	base := staticSource{"name": "base", "timeout": 5}
	etcd := &watchFixture{
		data: map[string]any{"port": 9000, "name": "override", "token": "old", "timeout": 10},
		changes: []map[string]any{
			{"port": 9002},
			{"port": 9003, "token": "bad-update", "timeout": "invalid"},
		},
		err: errors.New("stream finished"),
	}
	t.Setenv("WATCH_TEST_PORT", "9001")
	cfg := (&Config{sources: []sources.Source{base, etcd}}).FromEnv("WATCH_TEST_")
	var startup config
	if err := cfg.Bind(&startup); err != nil || len(etcd.started) != 0 {
		t.Fatalf("one-time bind = %+v, %v, started watches: %v", startup, err, etcd.started)
	}
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	var published []config
	err := Watch(ctx, cfg, func(value config) { published = append(published, value) })
	if err == nil || !strings.Contains(err.Error(), "Timeout") {
		t.Fatalf("watch returned %v", err)
	}
	want := []config{
		{Port: 9001, Timeout: 10, Token: "old", Name: "override"},
		{Port: 9001, Timeout: 5, Name: "base"},
	}
	if !reflect.DeepEqual(published, want) {
		t.Fatalf("published %+v, want %+v", published, want)
	}
	if !reflect.DeepEqual(etcd.started, []int64{13}) {
		t.Fatalf("watch revisions = %v", etcd.started)
	}
	if err := cfg.Close(); err != nil || !etcd.closed {
		t.Fatalf("closing config: %v, source closed = %t", err, etcd.closed)
	}
}

type staticSource map[string]any

func (s staticSource) Load() (map[string]any, error) { return s, nil }

func TestWatchReturnsFailures(t *testing.T) {
	type config struct {
		Port int `config:"port" required:"true"`
	}
	for _, initial := range []map[string]any{nil, {"port": 8000}} {
		terminal := errors.New("watch failed")
		source := &watchFixture{data: initial, err: terminal}
		count := 0
		ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
		err := Watch(ctx, &Config{sources: []sources.Source{source}}, func(config) { count++ })
		cancel()
		if initial == nil {
			if err == nil || len(source.started) != 0 || count != 0 {
				t.Fatalf("failed initial bind: watches=%v, published=%d, err=%v", source.started, count, err)
			}
		} else if !errors.Is(err, terminal) || count != 1 {
			t.Fatalf("terminal error: published=%d, err=%v", count, err)
		}
	}
}
