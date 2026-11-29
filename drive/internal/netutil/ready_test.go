package netutil_test

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/pkronstrom/svalbard/drive/internal/netutil"
)

func TestWaitReadyReturnsWhenTheServerExits(t *testing.T) {
	exited := make(chan error, 1)
	exited <- errors.New("llama-server stopped")
	err := netutil.WaitReady(context.Background(), "http://127.0.0.1:1/health", exited)
	if err == nil || err.Error() != "llama-server stopped" {
		t.Fatalf("WaitReady = %v, want the exit", err)
	}
}

func TestWaitReadyHonoursCancel(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 100*time.Millisecond)
	defer cancel()
	if err := netutil.WaitReady(ctx, "http://127.0.0.1:1/health", nil); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("WaitReady = %v, want the context's error", err)
	}
}

func TestWaitReadySucceeds(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {}))
	defer server.Close()
	if err := netutil.WaitReady(context.Background(), server.URL, nil); err != nil {
		t.Fatal(err)
	}
}

// A server that stopped and another program answering on its port is the
// stopped server, not a ready one.
func TestWaitReadyTrustsExitOverAnotherServersAnswer(t *testing.T) {
	other := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {}))
	defer other.Close()
	exited := make(chan error, 1)
	exited <- errors.New("llama-server stopped")
	if err := netutil.WaitReady(context.Background(), other.URL, exited); err == nil {
		t.Fatal("WaitReady = nil, want the exit")
	}
}
