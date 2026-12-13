package api

import (
	"context"
	"log"
	"sync"
	"sync/atomic"

	"github.com/wailsapp/wails/v2/pkg/runtime"

	"leme/internal/alerts"
	"leme/internal/platform/i18n"
	"leme/internal/platform/settings"
)

const alertsPrefix = "alerts:"

// WatchCrashes starts watching a connected cluster for pods that start
// crashing, if the user turned notifications on for it. Calling it again
// while it runs does nothing. The watch keeps the session from being closed
// as idle, and ends with it (disconnect) or with StopCrashes.
func (a *ClusterAPI) WatchCrashes(cluster string) error {
	if !settings.Load().Clusters[cluster].NotifyCrash || a.d.Hub.Has(alertsPrefix+cluster) {
		return nil
	}
	s, err := a.d.session(cluster)
	if err != nil {
		return err
	}
	a.d.stream(s, alertsPrefix+cluster, func(ctx context.Context) {
		alerts.Watch(ctx, s.Kube, func(crashes []alerts.Crash) {
			title, body := alerts.Summary(cluster, crashes, i18n.T)
			a.d.notify(title, body)
		})
	})
	return nil
}

// StopCrashes stops a cluster's crash notifications.
func (a *ClusterAPI) StopCrashes(cluster string) { a.d.Hub.Stop(alertsPrefix + cluster) }

var (
	notifyOnce   sync.Once
	notifyInited atomic.Bool // the service was set up (cleaned up on shutdown)
	notifyOK     bool        // set up and allowed by the user
)

// notify shows a desktop notification. The first one sets the service up
// (macOS asks the user for permission then); failures are only logged.
func (d *Deps) notify(title, body string) {
	ctx := d.Bus.Context()
	if ctx == context.Background() {
		return // window not started yet
	}
	notifyOnce.Do(func() {
		if err := runtime.InitializeNotifications(ctx); err != nil {
			log.Printf("notifications: %v", err)
			return
		}
		notifyInited.Store(true)
		if !runtime.IsNotificationAvailable(ctx) {
			return
		}
		ok, err := runtime.RequestNotificationAuthorization(ctx)
		if err != nil {
			log.Printf("notifications: %v", err)
		}
		notifyOK = ok
	})
	if !notifyOK {
		return
	}
	if err := runtime.SendNotification(ctx, runtime.NotificationOptions{ID: "leme-" + title, Title: title, Body: body}); err != nil {
		log.Printf("notification: %v", err)
	}
}

// cleanupNotifications releases the notification service (Linux keeps a
// D-Bus connection open).
func (d *Deps) cleanupNotifications(ctx context.Context) {
	if notifyInited.Load() {
		runtime.CleanupNotifications(ctx)
	}
}
