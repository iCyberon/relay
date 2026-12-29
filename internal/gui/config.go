package gui

import "github.com/icyberon/relay/internal/store"

type Config struct {
	Store          *store.Store
	StoreDir       string
	InitialRoom    store.RoomMeta
	DemoMode       bool
	HasTarget      bool
	StartDashboard bool
	Mode           string
}
