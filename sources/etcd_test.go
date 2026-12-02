package sources

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"go.etcd.io/etcd/client/v3"
)

func TestEtcdSourceRequiresTLS(t *testing.T) {
	for _, endpoints := range [][]string{{"example:2379"}, {"http://example:2379"}, {"https://example:2379", "example:2379"}} {
		_, err := NewEtcdSource(endpoints, "/config", "user", "test-password")
		if err == nil || !strings.Contains(err.Error(), "must use TLS") {
			t.Fatalf("endpoints %v: got %v", endpoints, err)
		}
	}
}

func TestEtcdSourceIntegration(t *testing.T) {
	client, endpoint := startEtcd(t)
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	put := func(key, value string) {
		t.Helper()
		if _, err := client.Put(ctx, key, value); err != nil {
			t.Fatal(err)
		}
	}

	prefix := "/" + t.Name()
	put(prefix+"/foo", "bar")
	put(prefix+"/baz/qux", "9007199254740993")
	put(prefix+"-other/ignored", "neighbor")
	source, err := NewEtcdSource([]string{endpoint}, prefix, "", "")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = source.Close() })

	data, revision, err := source.LoadSnapshot(ctx)
	if err != nil {
		t.Fatal(err)
	}
	want := map[string]any{"foo": "bar", "baz": map[string]any{"qux": json.Number("9007199254740993")}}
	if !reflect.DeepEqual(data, want) {
		t.Fatalf("loaded %#v, want %#v", data, want)
	}

	// The change occurs before the watcher exists and must still be observed.
	put(prefix+"/foo", "new-bar")
	stop := errors.New("stop after update")
	err = source.WatchFrom(ctx, revision, func(data map[string]any) error {
		if data["foo"] != "new-bar" {
			t.Errorf("updated foo = %#v", data["foo"])
		}
		return stop
	})
	if !errors.Is(err, stop) {
		t.Fatalf("watch returned %v, want callback error", err)
	}

	watchCtx, stopWatch := context.WithCancel(ctx)
	stopWatch()
	if err := source.WatchFrom(watchCtx, revision, func(map[string]any) error {
		t.Error("canceled watch delivered an update")
		return nil
	}); !errors.Is(err, context.Canceled) {
		t.Fatalf("canceled watch returned %v", err)
	}
	put(prefix+"/foo", "latest")
	_, latest, err := source.LoadSnapshot(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := client.Compact(ctx, latest); err != nil {
		t.Fatal(err)
	}
	err = source.WatchFrom(ctx, revision, func(map[string]any) error {
		t.Error("compacted watch delivered an update")
		return stop
	})
	if err == nil || !strings.Contains(err.Error(), "required revision has been compacted") {
		t.Fatalf("compacted watch returned %v", err)
	}

	put(prefix+"/db", "scalar")
	put(prefix+"/db/host", "localhost")
	if _, err := source.Load(); err == nil || !strings.Contains(err.Error(), "conflicting etcd configuration path") {
		t.Fatalf("conflicting keys returned %v", err)
	}
}

func startEtcd(t *testing.T) (*clientv3.Client, string) {
	t.Helper()
	binary, err := exec.LookPath("etcd")
	if err != nil {
		t.Skip("etcd binary required for isolated integration test")
	}
	dir := t.TempDir()
	endpoint := "unix://" + filepath.Join(dir, "client.sock")
	const loopback = "http://127.0.0.1:0"
	logPath := filepath.Join(dir, "etcd.log")
	logFile, err := os.Create(logPath)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = logFile.Close() })
	cmd := exec.Command(binary,
		"--data-dir", filepath.Join(dir, "data"),
		"--listen-client-urls", endpoint, "--advertise-client-urls", loopback,
		"--listen-peer-urls", loopback, "--initial-advertise-peer-urls", loopback,
		"--initial-cluster", "default="+loopback,
	)
	cmd.Env = slices.DeleteFunc(os.Environ(), func(variable string) bool {
		return strings.HasPrefix(variable, "ETCD_")
	})
	cmd.Stdout, cmd.Stderr = logFile, logFile
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	stopped := make(chan struct{})
	go func() {
		_ = cmd.Wait()
		cancel()
		close(stopped)
	}()
	t.Cleanup(func() {
		_ = cmd.Process.Kill()
		<-stopped
	})

	client, err := clientv3.New(clientv3.Config{Endpoints: []string{endpoint}, DialTimeout: time.Second})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = client.Close() })
	if _, err := client.Get(ctx, "/readiness"); err != nil {
		logs, _ := os.ReadFile(logPath)
		t.Fatalf("etcd startup: %v\n%s", err, logs)
	}
	return client, endpoint
}
