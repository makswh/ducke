//go:build windows

package notify

import (
	"git.sr.ht/~jackmordaunt/go-toast/v2"
)

func pushOSNotification(appName, iconPath, title, body string) error {
	n := toast.Notification{
		AppID: appName,
		Title: title,
		Body:  body,
		Icon:  iconPath,
		Audio: toast.Silent,
	}
	return n.Push()
}
