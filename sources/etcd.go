package sources

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"strings"
	"time"

	"go.etcd.io/etcd/client/v3"
)

// EtcdSource loads configuration from an etcd directory. Close it when done.
type EtcdSource struct {
	client *clientv3.Client
	prefix string
}

// NewEtcdSource creates a new EtcdSource. Authenticated endpoints must use TLS.
func NewEtcdSource(endpoints []string, prefix string, user string, password string) (*EtcdSource, error) {
	if user != "" || password != "" {
		for _, endpoint := range endpoints {
			if !strings.HasPrefix(endpoint, "https://") && !strings.HasPrefix(endpoint, "unixs:") {
				return nil, fmt.Errorf("authenticated etcd endpoints must use TLS")
			}
		}
	}
	cli, err := clientv3.New(clientv3.Config{
		Endpoints:   endpoints,
		DialTimeout: 5 * time.Second,
		Username:    user,
		Password:    password,
	})
	if err != nil {
		return nil, fmt.Errorf("creating etcd client: %w", err)
	}
	return &EtcdSource{client: cli, prefix: strings.TrimRight(prefix, "/") + "/"}, nil
}

// Close stops watches and releases the etcd client.
func (s *EtcdSource) Close() error {
	return s.client.Close()
}

// Load loads the configuration from etcd.
func (s *EtcdSource) Load() (map[string]any, error) {
	data, _, err := s.LoadSnapshot(context.Background())
	return data, err
}

// LoadSnapshot returns the configuration and the revision at which it was read.
func (s *EtcdSource) LoadSnapshot(ctx context.Context) (map[string]any, int64, error) {
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()

	resp, err := s.client.Get(ctx, s.prefix, clientv3.WithPrefix())
	if err != nil {
		return nil, 0, fmt.Errorf("getting config from etcd: %w", err)
	}

	data := make(map[string]any)
	for _, kv := range resp.Kvs {
		key := strings.TrimPrefix(string(kv.Key), s.prefix)
		if key == "" {
			continue
		}
		value := decodeEtcdValue(kv.Value)
		keys := strings.Split(key, "/")
		m := data
		for _, part := range keys[:len(keys)-1] {
			if _, ok := m[part]; !ok {
				m[part] = make(map[string]any)
			}
			child, ok := m[part].(map[string]any)
			if !ok {
				return nil, 0, fmt.Errorf("conflicting etcd configuration path %q", kv.Key)
			}
			m = child
		}
		leaf := keys[len(keys)-1]
		if existing, ok := m[leaf]; ok {
			_, oldIsMap := existing.(map[string]any)
			_, newIsMap := value.(map[string]any)
			if oldIsMap != newIsMap {
				return nil, 0, fmt.Errorf("conflicting etcd configuration path %q", kv.Key)
			}
		}
		m[leaf] = value
	}

	return data, resp.Header.Revision, nil
}

func decodeEtcdValue(raw []byte) any {
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.UseNumber()
	var value any
	if err := decoder.Decode(&value); err != nil || len(bytes.TrimSpace(raw[decoder.InputOffset():])) != 0 {
		return string(raw)
	}
	return value
}

// WatchFrom calls onChange with a full configuration after changes following
// revision. It runs until the context is canceled, the watch fails, or onChange
// returns an error.
func (s *EtcdSource) WatchFrom(ctx context.Context, revision int64, onChange func(map[string]any) error) error {
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()

	watch := s.client.Watch(ctx, s.prefix, clientv3.WithPrefix(), clientv3.WithRev(revision+1))
	for resp := range watch {
		if err := resp.Err(); err != nil {
			return fmt.Errorf("watching etcd config: %w", err)
		}
		if len(resp.Events) == 0 {
			continue
		}
		data, _, err := s.LoadSnapshot(ctx)
		if err != nil {
			return err
		}
		if err := onChange(data); err != nil {
			return err
		}
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	return fmt.Errorf("etcd configuration watch closed")
}

// Watch starts watching the configuration in the background until Close stops
// the client. Use WatchFrom for context cancellation and returned errors.
func (s *EtcdSource) Watch(onChange func(map[string]any)) error {
	ctx := s.client.Ctx()
	_, revision, err := s.LoadSnapshot(ctx)
	if err != nil {
		return err
	}
	go func() {
		err := s.WatchFrom(ctx, revision, func(data map[string]any) error {
			onChange(data)
			return nil
		})
		if err != nil && ctx.Err() == nil {
			slog.Error("etcd configuration watch failed", "error", err)
		}
	}()
	return nil
}
