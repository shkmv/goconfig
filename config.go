package goconfig

import (
	"context"
	"errors"
	"fmt"
	"io"
	"sync"

	"github.com/shkmv/goconfig/internal"
	"github.com/shkmv/goconfig/sources"
)

// Config represents a configuration object.
type Config struct {
	sources []sources.Source
	err     error
	bindMu  sync.Mutex
}

func New() *Config {
	return &Config{}
}

// FromEnv adds an environment variable source.
func (c *Config) FromEnv(prefix string) *Config {
	c.sources = append(c.sources, sources.NewEnvSource(prefix))
	return c
}

// FromFile adds a YAML file source.
func (c *Config) FromFile(path string) *Config {
	c.sources = append(c.sources, sources.NewFileSource(path))
	return c
}

// FromDotEnv adds a .env file source.
func (c *Config) FromDotEnv(path string) *Config {
	c.sources = append(c.sources, sources.NewDotEnvSource(path))
	return c
}

// FromEtcd adds an etcd source. Close the Config when done.
func (c *Config) FromEtcd(endpoints []string, prefix string, user string, password string) *Config {
	source, err := sources.NewEtcdSource(endpoints, prefix, user, password)
	if err != nil {
		c.err = errors.Join(c.err, err)
		return c
	}
	c.sources = append(c.sources, source)
	return c
}

// Close releases sources that hold resources.
func (c *Config) Close() error {
	var err error
	for _, src := range c.sources {
		if closer, ok := src.(io.Closer); ok {
			err = errors.Join(err, closer.Close())
		}
	}
	return err
}

// Bind loads the current configuration once and binds it to target.
func (c *Config) Bind(target any) error {
	c.bindMu.Lock()
	defer c.bindMu.Unlock()

	snapshots, err := c.loadSnapshots(context.Background())
	if err != nil {
		return err
	}
	return bindSnapshots(snapshots, target)
}

type revisionSource interface {
	sources.Source
	LoadSnapshot(context.Context) (map[string]any, int64, error)
	WatchFrom(context.Context, int64, func(map[string]any) error) error
}

type sourceSnapshot struct {
	data     map[string]any
	revision int64
	watch    revisionSource
}

func (c *Config) loadSnapshots(ctx context.Context) ([]sourceSnapshot, error) {
	if c.err != nil {
		return nil, c.err
	}
	snapshots := make([]sourceSnapshot, len(c.sources))
	for i, src := range c.sources {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		snapshot := &snapshots[i]
		var err error
		if watch, ok := src.(revisionSource); ok {
			snapshot.watch = watch
			snapshot.data, snapshot.revision, err = watch.LoadSnapshot(ctx)
		} else {
			snapshot.data, err = src.Load()
		}
		if err != nil {
			return nil, fmt.Errorf("loading config from %T: %w", src, err)
		}
	}
	return snapshots, nil
}

func bindSnapshots(snapshots []sourceSnapshot, target any) error {
	merged := make(map[string]any)
	for _, snapshot := range snapshots {
		internal.Merge(merged, snapshot.data)
	}
	if err := internal.Bind(merged, target); err != nil {
		return fmt.Errorf("binding configuration to target: %w", err)
	}
	return nil
}
