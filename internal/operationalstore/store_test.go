// SPDX-License-Identifier: Apache-2.0

package operationalstore

import (
	"context"
	"fmt"
	"io"
	"net"
	"os"
	"testing"
	"time"

	"github.com/testcontainers/testcontainers-go"
	"github.com/testcontainers/testcontainers-go/wait"
)

func TestMemoryStoreSeparatesModesAndCopiesValues(t *testing.T) {
	ctx := context.Background()
	store := NewMemory()
	defer store.Close()
	if err := store.Put(ctx, "checkpoint", "source", false, []byte("live")); err != nil {
		t.Fatal(err)
	}
	if err := store.Put(ctx, "checkpoint", "source", true, []byte("demo")); err != nil {
		t.Fatal(err)
	}
	live, found, err := store.Get(ctx, "checkpoint", "source", false)
	if err != nil || !found || string(live) != "live" {
		t.Fatalf("live read = %q, %t, %v", live, found, err)
	}
	demo, found, err := store.Get(ctx, "checkpoint", "source", true)
	if err != nil || !found || string(demo) != "demo" {
		t.Fatalf("demo read = %q, %t, %v", demo, found, err)
	}
	demo[0] = 'D'
	again, _, err := store.Get(ctx, "checkpoint", "source", true)
	if err != nil || string(again) != "demo" {
		t.Fatalf("store leaked a mutable value: %q, %v", again, err)
	}
}

func TestMemoryStoreDeleteIsModeScoped(t *testing.T) {
	ctx := context.Background()
	store := NewMemory()
	defer store.Close()
	for _, mode := range []bool{false, true} {
		if err := store.Put(ctx, "report-link", "report-1", mode, []byte("value")); err != nil {
			t.Fatal(err)
		}
	}
	if err := store.Delete(ctx, "report-link", "report-1", true); err != nil {
		t.Fatal(err)
	}
	if _, found, err := store.Get(ctx, "report-link", "report-1", true); err != nil || found {
		t.Fatalf("demo record remains: found=%t err=%v", found, err)
	}
	if _, found, err := store.Get(ctx, "report-link", "report-1", false); err != nil || !found {
		t.Fatalf("live record was deleted: found=%t err=%v", found, err)
	}
}

func TestMemoryStorePersistsEventCheckpoint(t *testing.T) {
	ctx := context.Background()
	store := NewMemory()
	defer store.Close()
	block, txID, err := store.LoadCheckpoint(ctx, "destination")
	if err != nil || block != 0 || txID != "" {
		t.Fatalf("initial checkpoint = %d, %q, %v", block, txID, err)
	}
	if err := store.SaveCheckpoint(ctx, "destination", 12, "tx-12"); err != nil {
		t.Fatal(err)
	}
	block, txID, err = store.LoadCheckpoint(ctx, "destination")
	if err != nil || block != 12 || txID != "tx-12" {
		t.Fatalf("saved checkpoint = %d, %q, %v", block, txID, err)
	}
}

func TestYSQLStoreModeIsolation(t *testing.T) {
	if os.Getenv("YUGABYTE_TEST_ENABLED") == "" {
		t.Skip("YugabyteDB integration test is not enabled")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 7*time.Minute)
	defer cancel()
	container, err := testcontainers.GenericContainer(ctx, testcontainers.GenericContainerRequest{
		ContainerRequest: testcontainers.ContainerRequest{
			Image:        "yugabytedb/yugabyte:2025.2.9.1-b3",
			Cmd:          []string{"bin/yugabyted", "start", "--daemon=false", "--ui=false", "--listen=0.0.0.0"},
			ExposedPorts: []string{"5433/tcp"},
			WaitingFor: wait.ForExec([]string{
				"ysqlsh", "-h", "127.0.0.1", "-p", "5433", "-U", "yugabyte", "-c", "select 1",
			}).WithStartupTimeout(5 * time.Minute),
		},
		Started: true,
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := container.Terminate(context.Background()); err != nil {
			t.Errorf("terminate YugabyteDB container: %v", err)
		}
	})
	host, err := container.Host(ctx)
	if err != nil {
		t.Fatal(err)
	}
	port, err := container.MappedPort(ctx, "5433/tcp")
	if err != nil {
		t.Fatal(err)
	}
	containerIP, err := container.ContainerIP(ctx)
	if err != nil {
		t.Fatal(err)
	}
	addresses := []string{net.JoinHostPort(containerIP, "5433"), net.JoinHostPort(host, port.Port())}
	deadline := time.Now().Add(20 * time.Second)
	address := ""
	for time.Now().Before(deadline) && address == "" {
		for _, candidate := range addresses {
			conn, err := net.DialTimeout("tcp", candidate, time.Second)
			if err == nil {
				conn.Close()
				address = candidate
				break
			}
		}
		if address == "" {
			time.Sleep(time.Second)
		}
	}
	if address == "" {
		logs, logErr := container.Logs(ctx)
		if logErr == nil {
			b, _ := io.ReadAll(io.LimitReader(logs, 1<<20))
			logs.Close()
			t.Fatalf("YSQL ports %v did not become reachable: %s", addresses, b)
		}
		t.Fatalf("YSQL ports %v did not become reachable: %v", addresses, logErr)
	}
	t.Setenv("DB_URL", fmt.Sprintf("postgresql://%s/yugabyte", address))
	t.Setenv("DB_USERNAME", "yugabyte")
	t.Setenv("DB_PASSWORD", "yugabyte")
	store, err := Open(ctx, "demo")
	if err != nil {
		logs, logErr := container.Logs(ctx)
		if logErr == nil {
			b, _ := io.ReadAll(io.LimitReader(logs, 1<<20))
			logs.Close()
			t.Fatalf("open YSQL store: %v\nYugabyteDB logs:\n%s", err, b)
		}
		t.Fatalf("open YSQL store: %v (read container logs: %v)", err, logErr)
	}
	defer store.Close()
	key := t.Name()
	for _, mode := range []bool{false, true} {
		if err := store.Put(ctx, "report-link", key, mode, []byte(map[bool]string{false: "live", true: "demo"}[mode])); err != nil {
			t.Fatal(err)
		}
	}
	for _, tc := range []struct {
		demo bool
		want string
	}{{false, "live"}, {true, "demo"}} {
		got, found, err := store.Get(ctx, "report-link", key, tc.demo)
		if err != nil || !found || string(got) != tc.want {
			t.Fatalf("read demo=%t: got %q, found=%t, err=%v", tc.demo, got, found, err)
		}
	}
	if err := store.SaveCheckpoint(ctx, "integration", 17, "tx-17"); err != nil {
		t.Fatal(err)
	}
	block, txID, err := store.LoadCheckpoint(ctx, "integration")
	if err != nil || block != 17 || txID != "tx-17" {
		t.Fatalf("checkpoint = %d, %q, %v", block, txID, err)
	}
}
