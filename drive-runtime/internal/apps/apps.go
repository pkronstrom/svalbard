package apps

import (
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"

	"github.com/pkronstrom/svalbard/drive-runtime/internal/browser"
	"github.com/pkronstrom/svalbard/drive-runtime/internal/netutil"
)

// Run serves the drive to the browser and opens an app in it, at its launch
// path when one is given, such as "index.html#/load?data_url=...".
func Run(ctx context.Context, stdout io.Writer, driveRoot, appName, launch string, opener func(string) error) error {
	// Refuse a bad name or launch path before anything listens or opens.
	if _, err := LaunchURL("http://localhost", appName, launch); err != nil {
		return err
	}
	appDir := filepath.Join(driveRoot, "apps", appName)
	info, err := os.Stat(appDir)
	if err != nil || !info.IsDir() {
		return fmt.Errorf("app not found: %s", appDir)
	}
	if opener == nil {
		opener = browser.Open
	}

	listener, port, err := netutil.Listen("127.0.0.1", 8083)
	if err != nil {
		return err
	}
	defer listener.Close()

	server := &http.Server{Handler: Handler(driveRoot, port)}
	defer server.Close()

	errCh := make(chan error, 1)
	go func() {
		if err := server.Serve(listener); err != nil && err != http.ErrServerClosed {
			errCh <- err
			return
		}
		errCh <- nil
	}()

	url, err := LaunchURL(fmt.Sprintf("http://localhost:%d", port), appName, launch)
	if err != nil {
		return err
	}
	if err := opener(url); err != nil {
		fmt.Fprintf(stdout, "  Open: %s\n", url)
	}
	fmt.Fprintf(stdout, "%s: %s\n", appName, url)

	select {
	case <-ctx.Done():
		return server.Close()
	case err := <-errCh:
		return err
	}
}

// OriginPlaceholder in a launch path stands for the app server's origin,
// escaped as a query value. The host writes it into the item URLs of the
// drive menu; the web launcher fills it in the same way.
const OriginPlaceholder = "{origin}"

// LaunchURL is the address that opens an app on the server at base. A launch
// path is joined under the app's folder as written, so its query, fragment
// and percent-escapes reach the app unchanged. A path that could lead
// anywhere else is refused: absolute, with a scheme or host, with a ".."
// segment in the app-relative path (escaped or not; URLs carried inside the
// query are not inspected, the handler confines every request), or with
// spaces, control characters or backslashes, which browsers read as slashes.
//
// {origin} in a launch path becomes base, escaped as a query value, before
// the path is checked: an app handed a file's URL in its query needs it
// absolute, and only the server knows its port.
func LaunchURL(base, appID, launch string) (string, error) {
	launch = strings.ReplaceAll(launch, OriginPlaceholder, url.QueryEscape(base))
	if appID == "" || strings.HasPrefix(appID, ".") || strings.ContainsAny(appID, `/\`) {
		return "", fmt.Errorf("invalid app: %q", appID)
	}
	prefix := base + "/apps/" + url.PathEscape(appID) + "/"
	if launch == "" {
		return prefix, nil
	}
	refuse := fmt.Errorf("invalid launch path for %s: %q", appID, launch)
	if strings.HasPrefix(launch, "/") || strings.ContainsFunc(launch, func(r rune) bool {
		return r <= ' ' || r == 0x7f || r == '\\'
	}) {
		return "", refuse
	}
	if u, err := url.Parse(launch); err != nil || u.Scheme != "" || u.Host != "" || u.Opaque != "" {
		return "", refuse
	}
	decoded, err := url.PathUnescape(launch)
	if err != nil {
		return "", refuse
	}
	for _, segment := range strings.FieldsFunc(decoded, func(r rune) bool { return strings.ContainsRune(`/\?#&=`, r) }) {
		if segment == ".." {
			return "", refuse
		}
	}
	return prefix + launch, nil
}

// Handler serves the drive to apps on this computer. It answers GET and HEAD
// sent to localhost or 127.0.0.1 at port, so a web page that rebinds its own
// name to this address can't read the drive. Hidden files and folders, any
// segment starting with ".", are not found, and files are read through an
// os.Root, so a symlink that leaves the drive is not found either.
func Handler(driveRoot string, port int) http.Handler {
	hosts := []string{fmt.Sprintf("localhost:%d", port), fmt.Sprintf("127.0.0.1:%d", port)}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet && r.Method != http.MethodHead {
			w.Header().Set("Allow", "GET, HEAD")
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
			return
		}
		if !strings.EqualFold(r.Host, hosts[0]) && r.Host != hosts[1] {
			http.Error(w, "unknown host", http.StatusMisdirectedRequest)
			return
		}
		for _, segment := range strings.Split(r.URL.Path, "/") {
			if strings.HasPrefix(segment, ".") || strings.Contains(segment, `\`) {
				http.NotFound(w, r)
				return
			}
		}
		// A root per request: Run starts a server per launch, and a
		// handler has no Close to release a root held for its lifetime.
		root, err := os.OpenRoot(driveRoot)
		if err != nil {
			http.Error(w, "the drive can't be read", http.StatusServiceUnavailable)
			return
		}
		defer root.Close()
		http.FileServerFS(confined{root.FS()}).ServeHTTP(w, r)
	})
}

// confined reports any name the root refuses, such as a symlink out of the
// drive, as not found, so the server answers 404 instead of 500.
type confined struct{ fs.FS }

func (c confined) Open(name string) (fs.File, error) {
	f, err := c.FS.Open(name)
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return nil, &fs.PathError{Op: "open", Path: name, Err: fs.ErrNotExist}
	}
	return f, err
}
