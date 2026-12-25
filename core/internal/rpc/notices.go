package rpc

import "time"

// The in-app notification center (docs/reference/local-rpc.md). Local only: none
// of these is in the remote allowlist, and remote sessions get no pushes.
const (
	MethodNotificationsList     = "notifications.list"
	MethodNotificationsAdd      = "notifications.add"
	MethodNotificationsMarkRead = "notifications.markRead"
	MethodNotificationsClear    = "notifications.clear"
	MethodSystemInfo            = "system.info"

	// NotifyNotification carries a NotificationNew when one is added.
	NotifyNotification = "notification"
	// NotifyNotificationsChanged carries NotificationsUnread after markRead or clear.
	NotifyNotificationsChanged = "notifications.changed"
)

// Notification levels.
const (
	LevelInfo  = "info"
	LevelOK    = "ok"
	LevelWarn  = "warn"
	LevelError = "error"
)

// NoticeItem is one notification. The UI writes the text from Kind and Params.
type NoticeItem struct {
	ID     int64             `json:"id"`
	Kind   string            `json:"kind"`
	Level  string            `json:"level"`
	Params map[string]string `json:"params"`
	Link   string            `json:"link,omitempty"`
	At     time.Time         `json:"at"`
	Read   bool              `json:"read"`
}

type NotificationsListParams struct {
	Limit int `json:"limit,omitempty"` // default 100, at most notices.Keep (200)
}

type NotificationsListResult struct {
	Items  []NoticeItem `json:"items"`
	Unread int          `json:"unread"`
}

// NotificationsAddParams is sent by the desktop shell (update notices).
type NotificationsAddParams struct {
	Kind   string            `json:"kind"`
	Level  string            `json:"level"`
	Params map[string]string `json:"params,omitempty"`
	Link   string            `json:"link,omitempty"`
	// Key groups repeats: an unread notification with the same key is replaced.
	Key string `json:"key,omitempty"`
}

type NotificationsMarkReadParams struct {
	IDs []int64 `json:"ids,omitempty"` // empty: all
}

type NotificationsUnread struct {
	Unread int `json:"unread"`
}

type NotificationNew struct {
	Item   NoticeItem `json:"item"`
	Unread int        `json:"unread"`
}

// SystemInfo reports the versions of the parts of the service.
type SystemInfo struct {
	CoreVersion   string `json:"coreVersion"`
	Go2rtcVersion string `json:"go2rtcVersion,omitempty"`
}
