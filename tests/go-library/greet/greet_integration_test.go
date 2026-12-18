//go:build integration

package greet_test

import (
	"context"
	"testing"

	"github.com/testcontainers/testcontainers-go"
)

// TestIntegrationBusyboxRuns проверяет, что тестовый контейнер запускается
// (нужен локальный Docker). Обычный task test его не выполняет.
func TestIntegrationBusyboxRuns(t *testing.T) {
	ctx := context.Background()

	ctr, err := testcontainers.Run(ctx, "busybox:1.37",
		testcontainers.WithCmd("sleep", "30"),
	)
	testcontainers.CleanupContainer(t, ctr)
	if err != nil {
		t.Fatalf("запуск контейнера: %v", err)
	}

	if !ctr.IsRunning() {
		t.Fatal("контейнер не работает")
	}
}
