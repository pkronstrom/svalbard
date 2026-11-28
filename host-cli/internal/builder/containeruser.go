package builder

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"runtime"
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
	if goos != "linux" || uid <= 0 || image == BrowserToolsImage {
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
		return fmt.Errorf("cannot remove build files in %s: some are not yours to delete (a container may have written them as root); remove them with: sudo rm -rf %q: %w", path, path, err)
	}
	return err
}
