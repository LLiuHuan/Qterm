package model

type NotificationPermission struct {
	Available  bool `json:"available"`
	Authorized bool `json:"authorized"`
}
