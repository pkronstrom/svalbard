package netutil

import (
	"context"
	"net/http"
	"time"
)

// WaitReady polls url until it answers 200, a value arrives on exited (the
// server stopped), or ctx ends. It sets no deadline of its own: a large
// model on a slow stick can take minutes to load, and the person can cancel.
func WaitReady(ctx context.Context, url string, exited <-chan error) error {
	client := &http.Client{Timeout: 2 * time.Second}
	ticker := time.NewTicker(500 * time.Millisecond)
	defer ticker.Stop()
	for {
		if resp, err := client.Get(url); err == nil {
			resp.Body.Close()
			if resp.StatusCode == http.StatusOK {
				// A server that already stopped can't have answered: another
				// program holds the port it failed to bind.
				select {
				case err := <-exited:
					return err
				default:
					return nil
				}
			}
		}
		select {
		case err := <-exited:
			return err
		case <-ctx.Done():
			return ctx.Err()
		case <-ticker.C:
		}
	}
}
