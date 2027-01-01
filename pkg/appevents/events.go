package appevents

// Centralized Wails event names shared between backend emitters and frontend listeners.
const (
	// Catalog, torrents, and favorites
	CatalogStatus        = "catalog:status"
	CatalogUpdated       = "catalog:updated"
	TorrentsSyncProgress = "torrents:sync-progress"
	TorrentsUpdated      = "torrents:updated"
	FavoritesUpdated     = "favorites:updated"

	// Game details and metadata enrichment
	GameEnriched       = "game:enriched"
	GameIconUpdated    = "game:icon-updated"
	GameReviewsUpdated = "game:reviews-updated"
	MetadataProgress   = "metadata:progress"
	MetadataP2PUpdated = "metadata:p2p:updated"

	// Downloads
	DownloadProgress = "download:progress"
	DownloadsUpdated = "downloads:updated"

	// Scraper addons
	ScrapersLog      = "scrapers:log"
	ScrapersProgress = "scrapers:progress"
	ScrapersUpdated  = "scrapers:updated"

	// Settings, system, and auto-updater
	SettingsUpdated     = "settings:updated"
	LogEntry            = "log:entry"
	NotificationClicked = "notification:clicked"
	TrayAction          = "tray:action"
	WailsFileDrop       = "wails:file-drop"
	UpdateAvailable     = "update:available"
	UpdateProgress      = "update:progress"
	UpdateApplying      = "update:applying"
	UpdateError         = "update:error"

	// Community P2P
	CommunityState            = "community:state"
	CommunityReady            = "community:ready"
	CommunityBanned           = "community:banned"
	CommunityNotify           = "community:notify"
	CommunityPeersUpdated     = "community:peers:updated"
	CommunityRoomUpdated      = "community:room:updated"
	CommunityMessage          = "community:message"
	CommunityMessageEdited    = "community:message:edited"
	CommunityMessageDeleted   = "community:message:deleted"
	CommunityDM               = "community:dm"
	CommunityDMEdited         = "community:dm:edited"
	CommunityDMDeleted        = "community:dm:deleted"
	CommunityDMStatus         = "community:dm:status"
	CommunityPinsUpdated      = "community:pins:updated"
	CommunitySharesUpdated    = "community:shares:updated"
	CommunityUploadsUpdated   = "community:uploads:updated"
	CommunityIndexProgress    = "community:index:progress"
	CommunityIndexTasks       = "community:index:tasks"
	CommunityChatFileIndexing = "community:chatfile:indexing"
	CommunityChatFileUpdated  = "community:chatfile:updated"
	CommunityQualityUpdated   = "community:quality:updated"
)
