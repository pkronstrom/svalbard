package builder

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"strings"
)

// hostOS is the operating system Docker runs on; tests replace it.
var hostOS = runtime.GOOS

// ContainerUserArgs are the docker run flags that make a container write
// files the invoking user owns. Pass them before the image name.
func ContainerUserArgs(image string) []string {
	return dockerUserArgs(hostOS, image, os.Getuid(), os.Getgid())
}

// dockerUserArgs runs containers as uid:gid on Linux, where Docker would
// otherwise write bind-mounted files as root and the next build could not
// delete them. Docker Desktop on macOS and Windows maps ownership itself.
// The uid has no home in the image, so HOME (and with it npm's cache) moves
// to the container's /tmp, which leaves nothing on the vault.
//
// The browser image keeps root: zimit's entrypoint appends its ad and
// tracker blocklist to /etc/hosts and Browsertrix sets Chromium up as root.
func dockerUserArgs(goos, image string, uid, gid int) []string {
	if !ownershipMatters(goos, uid) || image == BrowserToolsImage {
		return nil
	}
	return []string{"--user", fmt.Sprintf("%d:%d", uid, gid), "-e", "HOME=/tmp"}
}

// removeBuildFiles deletes a build directory. When some files are not the
// user's to delete, typically ones a container wrote as root, the error says
// so and how to remove them.
func removeBuildFiles(path string) error {
	err := os.RemoveAll(path)
	if errors.Is(err, fs.ErrPermission) {
		return fmt.Errorf("cannot remove build files in %s: some are not yours to delete (a container may have written them as root); remove them with: sudo rm -rf %s: %w", path, shellQuote(path), err)
	}
	return err
}

// ownershipMatters reports whether files a root container writes into bind
// mounts would be root's on the host: on Linux, for a non-root user.
func ownershipMatters(goos string, uid int) bool {
	return goos == "linux" && uid > 0
}

// ContainerCommand is what follows the image name in docker run, for this
// host. written are the container paths the tool may write under.
func ContainerCommand(image, tool string, args, written []string) []string {
	return containerCommand(hostOS, image, os.Getuid(), os.Getgid(), tool, args, written)
}

// containerCommand is the tool and its args, except for the browser image on
// Linux: that image runs as root (see dockerUserArgs), so a shell runs the
// tool, keeps its exit status and hands the written paths back to uid:gid.
// The image's entrypoint execs its arguments, so the shell replaces the tool.
func containerCommand(goos, image string, uid, gid int, tool string, args, written []string) []string {
	if !ownershipMatters(goos, uid) || image != BrowserToolsImage || len(written) == 0 {
		return append([]string{tool}, args...)
	}
	quoted := make([]string, len(written))
	for i, path := range written {
		quoted[i] = shellQuote(path)
	}
	script := fmt.Sprintf(`"$@"; status=$?; chown -R %d:%d %s 2>/dev/null; exit $status`, uid, gid, strings.Join(quoted, " "))
	return append([]string{"sh", "-c", script, "sh", tool}, args...)
}

// removableWorkdir reports whether workdir is a recipe's own folder directly
// under <root>/.staging/build, so removing it cannot reach anything else.
func removableWorkdir(root, id, workdir string) bool {
	if id == "" || id == "." || id == ".." || strings.ContainsAny(id, `/\`) {
		return false
	}
	return filepath.Dir(workdir) == filepath.Join(root, ".staging", "build")
}

// shellQuote quotes s as one POSIX shell word.
func shellQuote(s string) string {
	return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'"
}
