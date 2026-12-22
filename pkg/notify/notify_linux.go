//go:build linux

package notify

import (
	"context"
	"os/exec"
	"time"

	"github.com/godbus/dbus/v5"
)

func pushOSNotification(appName, iconPath, title, body string) error {
	if err := pushDBusNotification(appName, iconPath, title, body); err == nil {
		return nil
	}
	return pushNotifySend(appName, iconPath, title, body)
}

func pushDBusNotification(appName, iconPath, title, body string) error {
	conn, err := dbus.ConnectSessionBus()
	if err != nil {
		return err
	}
	defer conn.Close()

	obj := conn.Object("org.freedesktop.Notifications", "/org/freedesktop/Notifications")
	hints := map[string]dbus.Variant{
		"desktop-entry": dbus.MakeVariant("ducke"),
		"urgency":       dbus.MakeVariant(byte(1)),
	}
	call := obj.Call(
		"org.freedesktop.Notifications.Notify",
		0,
		appName,
		uint32(0),
		iconPath,
		title,
		body,
		[]string{},
		hints,
		int32(5000),
	)
	return call.Err
}

func pushNotifySend(appName, iconPath, title, body string) error {
	bin, err := exec.LookPath("notify-send")
	if err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()

	args := []string{"-a", appName}
	if iconPath != "" {
		args = append(args, "-i", iconPath)
	}
	args = append(args, "--", title, body)
	return exec.CommandContext(ctx, bin, args...).Run()
}
