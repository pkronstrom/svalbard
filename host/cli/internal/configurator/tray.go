package configurator

import (
	"context"
	"os"
	"time"

	"github.com/gogpu/systray"

	"github.com/pkronstrom/svalbard/lib/launcher"
	traykit "github.com/pkronstrom/svalbard/lib/launcher/tray"
)

// trayOrWait runs serve, showing the tray on the main thread while it runs
// unless SVALBARD_NO_TRAY is set or the desktop cannot show one. The tray's
// loop has no public stop, so with a tray the process exits once serve has
// returned and cleaned up.
func trayOrWait(srv *Server, inst launcher.Instance, stop context.CancelFunc, serve func() error) error {
	if os.Getenv("SVALBARD_NO_TRAY") != "" || traykit.Available() != nil || traykit.Prepare() != nil {
		return serve()
	}
	done := make(chan error, 1)
	go func() { done <- serve() }()
	go func() {
		if err := <-done; err != nil {
			inst.Record("Configurator stopped: " + err.Error())
			os.Exit(1)
		}
		os.Exit(0)
	}()

	icon := traykit.Icon()
	tray := systray.New().SetIcon(icon).SetTemplateIcon(icon).SetTooltip("Svalbard configurator")
	menu := systray.NewMenu()
	status := menu.Add(srv.jobs.Summary(), nil)
	status.SetDisabled(true)
	menu.Add("Open configurator", func() {
		go func() {
			reply, err := inst.Request("open")
			if err == nil {
				err = OpenBrowser(reply.File)
			}
			if err != nil {
				tray.ShowNotification("Svalbard", "Could not open the configurator: "+err.Error())
			}
		}()
	})
	stopWork := menu.Add("Stop running work", func() { srv.jobs.CancelAll() })
	menu.AddSeparator()
	quit := menu.Add("Quit configurator", func() { stop() })
	refresh := func() {
		summary := srv.jobs.Summary()
		running := summary != "Nothing running"
		status.SetLabel(summary)
		stopWork.SetDisabled(!running)
		if running {
			quit.SetLabel("Quit configurator (stops running work)")
		} else {
			quit.SetLabel("Quit configurator")
		}
	}
	refresh()
	go func() {
		for range time.Tick(2 * time.Second) {
			refresh()
		}
	}()
	tray.SetMenu(menu).Show()
	defer tray.Remove()
	return tray.Run()
}
