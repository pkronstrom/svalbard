// Package launcher runs one detached local web server per key and lets
// later launches find it. A private Unix socket answers open, status and
// stop. Only its owning user can reach it. Clients never identify servers by
// TCP port or PID, and never send signals to a PID read from disk.
package launcher

import (
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"time"

	"golang.org/x/sys/unix"
)

// Instance names the socket, lock and log of one server.
type Instance struct{ Dir, Socket, Lock, Log string }

// New returns the instance for key in the user's private directory
// /tmp/<prefix>-<uid>, creating the directory with mode 0700.
// SVALBARD_LAUNCH_DIR replaces /tmp, so test runs keep their servers apart
// from the owner's.
func New(prefix, key string) (Instance, error) {
	// Keep sockaddr_un below Darwin's 104-byte limit even for long keys.
	base := "/tmp"
	if dir := os.Getenv("SVALBARD_LAUNCH_DIR"); dir != "" {
		base = dir
	}
	dir := filepath.Join(base, prefix+"-"+strconv.Itoa(os.Getuid()))
	if socket := filepath.Join(dir, strings.Repeat("0", 32)+".sock"); len(socket) >= 104 {
		return Instance{}, fmt.Errorf("SVALBARD_LAUNCH_DIR %s is too long for a socket path; use a shorter one", base)
	}
	if err := os.Mkdir(dir, 0o700); err != nil && !os.IsExist(err) {
		return Instance{}, err
	}
	info, err := os.Lstat(dir)
	if err != nil {
		return Instance{}, err
	}
	if !info.IsDir() || info.Mode().Perm() != 0o700 || int(info.Sys().(*syscall.Stat_t).Uid) != os.Getuid() {
		return Instance{}, fmt.Errorf("private launch directory %s must belong to this user with mode 0700", dir)
	}
	digest := sha256.Sum256([]byte(key))
	stem := filepath.Join(dir, fmt.Sprintf("%x", digest[:16]))
	return Instance{dir, stem + ".sock", stem + ".lock", stem + ".log"}, nil
}

// DirectoryKey identifies the directory at path by device and inode, so
// Finder and Terminal find the same instance even when they spell the path
// with different Unicode normalization, letter case or symlinks.
func DirectoryKey(path string) (string, error) {
	canonical, err := filepath.EvalSymlinks(path)
	if err != nil {
		return "", err
	}
	info, err := os.Stat(canonical)
	if err != nil {
		return "", err
	}
	stat := info.Sys().(*syscall.Stat_t)
	return fmt.Sprintf("%d/%d", stat.Dev, stat.Ino), nil
}

// Reply is a server's answer on the control socket.
type Reply struct{ URL, File, Error string }

// Request sends command to the running server.
func (i Instance) Request(command string) (Reply, error) {
	conn, err := net.DialTimeout("unix", i.Socket, 250*time.Millisecond)
	if err != nil {
		return Reply{}, err
	}
	defer conn.Close()
	conn.SetDeadline(time.Now().Add(2 * time.Second))
	if _, err := fmt.Fprintln(conn, command); err != nil {
		return Reply{}, err
	}
	var r Reply
	err = json.NewDecoder(io.LimitReader(conn, 8192)).Decode(&r)
	if err == nil && r.Error != "" {
		err = errors.New(r.Error)
	}
	return r, err
}

// NotRunning reports whether a Request failed because no server listens.
func NotRunning(err error) bool {
	return errors.Is(err, os.ErrNotExist) || errors.Is(err, syscall.ECONNREFUSED)
}

// TryLock takes the instance lock that a running server holds for its whole
// life. It reports free=false, and no error, when another process holds it.
func (i Instance) TryLock() (*os.File, bool, error) {
	f, err := os.OpenFile(i.Lock, os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil {
		return nil, false, err
	}
	if err := unix.Flock(int(f.Fd()), unix.LOCK_EX|unix.LOCK_NB); err != nil {
		f.Close()
		if errors.Is(err, unix.EWOULDBLOCK) {
			return nil, false, nil
		}
		return nil, false, err
	}
	return f, true, nil
}

// StartDetached starts exe with args in its own session from /, logging to
// the instance log. The child inherits lock as file descriptor 3, which
// VerifyInherited checks, and holds it across exec and setsid.
func (i Instance) StartDetached(exe string, args, env []string, lock *os.File) (*os.Process, <-chan error, error) {
	log, err := os.OpenFile(i.Log, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o600)
	if err != nil {
		return nil, nil, err
	}
	defer log.Close()
	cmd := exec.Command(exe, args...)
	// Start in a host directory so cwd itself doesn't tie the server to a disk.
	cmd.Dir = "/"
	cmd.Env = append(os.Environ(), env...)
	cmd.ExtraFiles = []*os.File{lock}
	cmd.Stdout = log
	cmd.Stderr = log
	cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
	if err := cmd.Start(); err != nil {
		return nil, nil, fmt.Errorf("start server: %w", err)
	}
	done := make(chan error, 1)
	go func() { done <- cmd.Wait() }()
	return cmd.Process, done, nil
}

// ProgramDir holds the host copy of a server program that lives on a
// removable disk. HostCopy writes it and RemoveHostCopy removes it.
func (i Instance) ProgramDir() string {
	return strings.TrimSuffix(i.Lock, ".lock") + ".run"
}

// HostCopy copies exe into ProgramDir and returns the copy's path. macOS
// revokes a running program's own file when its volume is unmounted, and
// the process then spins on page-ins that fail instead of exiting, so a
// server that outlives a sleep or a replug must not run from the disk. Only
// the holder of the instance lock calls it. The copy is renamed into place,
// never rewritten, so no running program's file changes under it.
func (i Instance) HostCopy(exe string) (string, error) {
	dir := i.ProgramDir()
	if err := os.Mkdir(dir, 0o700); err != nil && !os.IsExist(err) {
		return "", err
	}
	if info, err := os.Lstat(dir); err != nil || !info.IsDir() {
		return "", fmt.Errorf("program directory %s is not a directory", dir)
	}
	source, err := os.Open(exe)
	if err != nil {
		return "", err
	}
	defer source.Close()
	copyFile, err := os.CreateTemp(dir, ".copy-*")
	if err != nil {
		return "", err
	}
	_, copyErr := io.Copy(copyFile, source)
	if err := errors.Join(copyErr, copyFile.Chmod(0o700), copyFile.Close()); err != nil {
		os.Remove(copyFile.Name())
		return "", err
	}
	program := filepath.Join(dir, filepath.Base(exe))
	if err := os.Rename(copyFile.Name(), program); err != nil {
		os.Remove(copyFile.Name())
		return "", err
	}
	return program, nil
}

// RemoveHostCopy removes ProgramDir. The server calls it before it releases
// the instance lock, so no launch is writing a new copy meanwhile.
func (i Instance) RemoveHostCopy() {
	_ = os.RemoveAll(i.ProgramDir())
}

// VerifyInherited checks that file descriptor 3 is this instance's lock,
// passed by StartDetached, and still held. The caller closes it on exit.
func (i Instance) VerifyInherited() (*os.File, error) {
	inherited := os.NewFile(3, "launch-lock")
	if inherited == nil {
		return nil, errors.New("no launch lock was passed")
	}
	supplied, err := inherited.Stat()
	if err != nil {
		return nil, errors.New("no launch lock was passed")
	}
	expected, err := os.Stat(i.Lock)
	if err != nil || !os.SameFile(supplied, expected) || unix.Flock(3, unix.LOCK_EX|unix.LOCK_NB) != nil {
		inherited.Close()
		return nil, errors.New("invalid launch lock")
	}
	return inherited, nil
}

// Join asks the server for command until it answers, for up to timeout.
// When child is the server this caller started and it never becomes ready,
// Join stops it so that no unready server keeps holding the instance.
func (i Instance) Join(command string, child *os.Process, childDone <-chan error, timeout time.Duration) (Reply, error) {
	deadline := time.NewTimer(timeout)
	defer deadline.Stop()
	for {
		reply, err := i.Request(command)
		if err == nil {
			return reply, nil
		}
		if !NotRunning(err) {
			return Reply{}, fmt.Errorf("server control: %w. Log: %s", err, i.Log)
		}
		select {
		case err := <-childDone:
			return Reply{}, fmt.Errorf("server exited before becoming ready (%v). Check %s", err, i.Log)
		case <-deadline.C:
			if child != nil {
				_ = child.Signal(syscall.SIGTERM)
				select {
				case <-childDone:
				case <-time.After(time.Second):
					_ = child.Kill()
					<-childDone
				}
			}
			return Reply{}, fmt.Errorf("server did not become ready in %d seconds. Check %s", int(timeout.Seconds()), i.Log)
		case <-time.After(50 * time.Millisecond):
		}
	}
}

// WaitReleased waits until the server has released the instance lock,
// which it holds until its workers, databases and listeners close.
func (i Instance) WaitReleased(timeout time.Duration) error {
	deadline := time.Now().Add(timeout)
	for {
		f, free, err := i.TryLock()
		if err != nil {
			return err
		}
		if free {
			f.Close()
			return nil
		}
		if time.Now().After(deadline) {
			return fmt.Errorf("shutdown is still pending. Check %s before ejecting", i.Log)
		}
		time.Sleep(50 * time.Millisecond)
	}
}

// Record appends a timestamped line to the instance log.
func (i Instance) Record(message string) {
	f, err := os.OpenFile(i.Log, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o600)
	if err != nil {
		return
	}
	defer f.Close()
	fmt.Fprintln(f, time.Now().UTC().Format(time.RFC3339), message)
}
