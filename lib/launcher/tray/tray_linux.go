package tray

import (
	"context"
	"fmt"
	"os"
	"time"

	"github.com/godbus/dbus/v5"
)

// Available reports why this desktop cannot show a tray icon: no session
// bus, or no StatusNotifier host to draw it.
func Available() error {
	if os.Getenv("DBUS_SESSION_BUS_ADDRESS") == "" {
		return fmt.Errorf("no desktop D-Bus session")
	}
	conn, err := dbus.ConnectSessionBus()
	if err != nil {
		return err
	}
	defer conn.Close()
	var owner bool
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	err = conn.BusObject().CallWithContext(ctx, "org.freedesktop.DBus.NameHasOwner", 0, "org.kde.StatusNotifierWatcher").Store(&owner)
	if err != nil {
		return err
	}
	if !owner {
		return fmt.Errorf("the desktop has no system tray")
	}
	return nil
}

// Prepare needs nothing on Linux.
func Prepare() error { return nil }
