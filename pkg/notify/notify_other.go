//go:build !windows && !linux

package notify

func pushOSNotification(appName, iconPath, title, body string) error {
	return nil
}
