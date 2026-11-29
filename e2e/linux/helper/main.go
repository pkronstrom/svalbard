// The Linux suite's helper inside the container, built for linux by the
// setup. Two commands:
//
//	proxy <addr>   an HTTP proxy to this container's loopback servers, which
//	               Chrome on the Mac uses for every 127.0.0.1 and localhost
//	               URL, so Host and Origin reach the atlas unchanged.
//	request <cmd>  sends cmd (open, status, stop) to the atlas's launch socket
//	               under $SVALBARD_LAUNCH_DIR and prints the reply.
package main

import (
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httputil"
	"os"
	"path/filepath"
	"time"
)

func main() {
	if len(os.Args) != 3 {
		fail("usage: helper proxy <addr> | helper request <open|status|stop>")
	}
	switch os.Args[1] {
	case "proxy":
		fail(http.ListenAndServe(os.Args[2], proxy()))
	case "request":
		request(os.Args[2])
	default:
		fail("unknown command " + os.Args[1])
	}
}

func fail(v any) {
	fmt.Fprintln(os.Stderr, v)
	os.Exit(1)
}

// loopback reports whether hostport names this container's loopback, the
// only place the proxy goes.
func loopback(hostport string) bool {
	host, _, err := net.SplitHostPort(hostport)
	return err == nil && (host == "127.0.0.1" || host == "localhost")
}

func proxy() http.Handler {
	forward := &httputil.ReverseProxy{
		Rewrite: func(r *httputil.ProxyRequest) {
			// The request line already holds the absolute URL; keep its Host.
			r.Out.URL.Scheme = "http"
			r.Out.URL.Host = r.In.URL.Host
			r.Out.Host = r.In.Host
		},
		Transport:     &http.Transport{Proxy: nil, DisableCompression: true},
		FlushInterval: -1,
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		target := r.URL.Host
		if r.Method == http.MethodConnect {
			target = r.Host
		}
		if !loopback(target) {
			http.Error(w, "only this container's loopback", http.StatusForbidden)
			return
		}
		if r.Method != http.MethodConnect {
			forward.ServeHTTP(w, r)
			return
		}
		// CONNECT carries ws:// connections: a plain tunnel.
		upstream, err := net.DialTimeout("tcp", target, 5*time.Second)
		if err != nil {
			http.Error(w, err.Error(), http.StatusBadGateway)
			return
		}
		client, buffered, err := http.NewResponseController(w).Hijack()
		if err != nil {
			upstream.Close()
			return
		}
		io.WriteString(client, "HTTP/1.1 200 Connection established\r\n\r\n")
		go func() {
			io.Copy(upstream, buffered)
			upstream.(*net.TCPConn).CloseWrite()
		}()
		io.Copy(client, upstream)
		client.Close()
		upstream.Close()
	})
}

// request talks to the one atlas instance this container runs:
// $SVALBARD_LAUNCH_DIR/svalbard-desktop-<uid>/<key>.sock.
func request(command string) {
	sockets, _ := filepath.Glob(filepath.Join(os.Getenv("SVALBARD_LAUNCH_DIR"), "svalbard-desktop-*", "*.sock"))
	if len(sockets) != 1 {
		fail(fmt.Sprintf("want one atlas socket, found %d", len(sockets)))
	}
	conn, err := net.DialTimeout("unix", sockets[0], 3*time.Second)
	if err != nil {
		fail(err)
	}
	defer conn.Close()
	conn.SetDeadline(time.Now().Add(3 * time.Second))
	if _, err := io.WriteString(conn, command+"\n"); err != nil {
		fail(err)
	}
	if _, err := io.Copy(os.Stdout, conn); err != nil {
		fail(err)
	}
}
