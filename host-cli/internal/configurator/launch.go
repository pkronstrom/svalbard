package configurator

import (
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"time"

	"github.com/pkronstrom/svalbard/launcher"
)

// storageKey names the sessionStorage entry the page reads its key from.
const storageKey = "svalbard-configurator-key"

// instance is the user's one configurator server.
func instance() (launcher.Instance, error) {
	return launcher.New("svalbard-configurator", "configurator")
}

// Launch starts or reuses the configurator and opens it in the browser.
// With --no-open it only prints the address; status prints the address of a
// running server, and stop cancels its jobs and waits until it has exited.
func Launch(args []string, out io.Writer, open func(string) error) error {
	inst, err := instance()
	if err != nil {
		return err
	}
	command := "open"
	switch {
	case len(args) == 0:
	case len(args) == 1 && args[0] == "--no-open":
		command = "status"
	case len(args) == 1 && (args[0] == "status" || args[0] == "stop"):
		reply, err := inst.Request(args[0])
		if launcher.NotRunning(err) {
			fmt.Fprintln(out, "The configurator is not running.")
			return nil
		}
		if err != nil {
			return err
		}
		if args[0] == "stop" {
			if err := inst.WaitReleased(30 * time.Second); err != nil {
				return err
			}
			fmt.Fprintln(out, "Configurator stopped.")
			return nil
		}
		fmt.Fprintln(out, reply.URL)
		return nil
	default:
		return errors.New("usage: svalbard launch [--no-open | status | stop]")
	}
	lock, free, err := inst.TryLock()
	if err != nil {
		return err
	}
	var child *os.Process
	var childDone <-chan error
	if free {
		exe, exeErr := os.Executable()
		if exeErr != nil {
			lock.Close()
			return exeErr
		}
		child, childDone, err = inst.StartDetached(exe, []string{"launch", "--serve"}, nil, lock)
		lock.Close()
		if err != nil {
			return err
		}
	}
	reply, err := inst.Join(command, child, childDone, 20*time.Second)
	if err != nil {
		return fmt.Errorf("configurator: %w", err)
	}
	if command == "open" {
		if err := open(reply.File); err != nil {
			inst.Record("Browser opener failed: " + err.Error())
			return fmt.Errorf("open %s in your browser. Browser error: %w. Log: %s", reply.URL, err, inst.Log)
		}
	}
	fmt.Fprintln(out, reply.URL)
	return nil
}

// Serve runs the detached server that Launch starts, until a stop request
// or ctx ends it. Running jobs are cancelled first, and Serve returns once
// they have stopped.
func Serve(ctx context.Context) error {
	inst, err := instance()
	if err != nil {
		return err
	}
	inherited, err := inst.VerifyInherited()
	if err != nil {
		return fmt.Errorf("%w; use svalbard launch", err)
	}
	defer inherited.Close()
	deps, err := NewDeps()
	if err != nil {
		return err
	}
	key := rand.Text()
	dir, err := DefaultStoreDir()
	if err != nil {
		return err
	}
	srv := New(deps, key, NewStore(dir))
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return err
	}
	addr := listener.Addr().String()
	session := launcher.NewSession(inst, storageKey, "Open the configurator")
	srv.redeem = session.Redeem
	httpServer := &http.Server{Handler: srv.Handler(addr), ReadHeaderTimeout: 10 * time.Second}
	served := make(chan error, 1)
	go func() { served <- httpServer.Serve(listener) }()
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	if err := session.Ready(ctx, "http://"+addr+"/", key, cancel); err != nil {
		httpServer.Close()
		return err
	}
	return trayOrWait(srv, inst, cancel, func() error {
		defer session.Close()
		select {
		case <-ctx.Done():
		case err := <-served:
			return err
		}
		srv.shutdown()
		shutdownCtx, done := context.WithTimeout(context.Background(), 5*time.Second)
		defer done()
		return httpServer.Shutdown(shutdownCtx)
	})
}
