package database

// SteamMovie represents a video trailer from Steam
type SteamMovie struct {
	ID        int    `json:"id"`
	Name      string `json:"name"`
	Thumbnail string `json:"thumbnail"`
	MP4       string `json:"mp4,omitempty"`
	Webm      string `json:"webm,omitempty"`
	HLS       string `json:"hls,omitempty"`
}

// GameEntity represents a game entry with remote and steam metadata joined
type GameEntity struct {
	ID           int64  `json:"id"`
	RawName      string `json:"rawName"`
	CleanTitle   string `json:"cleanTitle"`
	SearchTitle  string `json:"searchTitle"`
	CanonicalKey string `json:"canonicalKey,omitempty"`
	RemotePath   string `json:"remotePath"`
	SizeBytes    int64  `json:"sizeBytes"`
	SizeDisplay  string `json:"sizeDisplay"`
	IsDirectory  bool   `json:"isDirectory"`
	IsCollection bool   `json:"isCollection"`
	ParentPath   string `json:"parentPath"`
	SteamAppID   int    `json:"steamAppId"`
	SteamSynced  bool   `json:"steamSynced"`
	// Joined Steam Metadata
	SteamTitle          string       `json:"steamTitle,omitempty"`
	ShortDescription    string       `json:"shortDescription,omitempty"`
	DetailedDescription string       `json:"detailedDescription,omitempty"`
	HeaderImage         string       `json:"headerImage,omitempty"`
	CapsuleImage        string       `json:"capsuleImage,omitempty"`
	BackgroundImage     string       `json:"backgroundImage,omitempty"`
	IconURL             string       `json:"iconUrl,omitempty"`
	Screenshots         []string     `json:"screenshots,omitempty"`
	Movies              []SteamMovie `json:"movies,omitempty"`
	Genres              []string     `json:"genres,omitempty"`
	Tags                []string     `json:"tags,omitempty"`
	Developers          []string     `json:"developers,omitempty"`
	Publishers          []string     `json:"publishers,omitempty"`
	ReleaseDate         string       `json:"releaseDate,omitempty"`
	ControllerSupport   string       `json:"controllerSupport,omitempty"`
	PCRequirements      string       `json:"pcRequirements,omitempty"`
	MetacriticScore     int          `json:"metacriticScore,omitempty"`
	ReviewScoreDesc     string       `json:"reviewScoreDesc,omitempty"`
	ReviewPercent       int          `json:"reviewPercent,omitempty"`
	TotalReviews        int          `json:"totalReviews,omitempty"`
	// Torrent & DDL Source Metadata
	SourceType    string   `json:"sourceType,omitempty"` // "ftp", "torrent", "ddl"
	TorrentSource string   `json:"torrentSource,omitempty"`
	MagnetURI     string   `json:"magnetUri,omitempty"`
	URIs          []string `json:"uris,omitempty"`
	Hosters       []string `json:"hosters,omitempty"`
	UploadDate    string   `json:"uploadDate,omitempty"`
	CreatedAt     string   `json:"createdAt,omitempty"`
	UpdatedAt     string   `json:"updatedAt,omitempty"`
	// Favorites Metadata
	FavoriteStatus string `json:"favoriteStatus,omitempty"` // "planned", "playing", "completed"
	// Release variants / duplicates
	Variants []GameVariant `json:"variants,omitempty"`
}

// FavoriteItem represents a game saved to user's favorites / backlog
type FavoriteItem struct {
	GameID          int64      `json:"gameId"`
	Status          string     `json:"status"` // "planned", "playing", "completed"
	AddedAt         string     `json:"addedAt"`
	UpdatedAt       string     `json:"updatedAt"`
	CustomExePath   string     `json:"customExePath"`
	LaunchArguments string     `json:"launchArguments"`
	Game            GameEntity `json:"game"`
}

// GameVariant represents an alternative release/repack/version of a game
type GameVariant struct {
	ID            int64    `json:"id"`
	RawName       string   `json:"rawName"`
	CleanTitle    string   `json:"cleanTitle"`
	SizeBytes     int64    `json:"sizeBytes"`
	SizeDisplay   string   `json:"sizeDisplay"`
	SourceType    string   `json:"sourceType"`
	TorrentSource string   `json:"torrentSource,omitempty"`
	RemotePath    string   `json:"remotePath,omitempty"`
	MagnetURI     string   `json:"magnetUri,omitempty"`
	URIs          []string `json:"uris,omitempty"`
	Hosters       []string `json:"hosters,omitempty"`
	UploadDate    string   `json:"uploadDate,omitempty"`
	CreatedAt     string   `json:"createdAt,omitempty"`
	UpdatedAt     string   `json:"updatedAt,omitempty"`
	IsDirectory   bool     `json:"isDirectory"`
	SteamAppID    int      `json:"steamAppId,omitempty"`
}

// HydraDownloadItem represents a single item inside a Hydra torrent source list
type HydraDownloadItem struct {
	Title      string   `json:"title"`
	FileSize   string   `json:"fileSize"`
	URIs       []string `json:"uris"`
	UploadDate string   `json:"uploadDate"`
}

// HydraSourceFile represents the root structure of a Hydra source JSON file
type HydraSourceFile struct {
	Name      string              `json:"name"`
	Downloads []HydraDownloadItem `json:"downloads"`
}

// SteamMetadata represents detailed information fetched from Steam Store API
type SteamMetadata struct {
	AppID               int          `json:"appId"`
	Title               string       `json:"title"`
	ShortDescription    string       `json:"shortDescription"`
	DetailedDescription string       `json:"detailedDescription"`
	HeaderImage         string       `json:"headerImage"`
	CapsuleImage        string       `json:"capsuleImage"`
	BackgroundImage     string       `json:"backgroundImage"`
	IconURL             string       `json:"iconUrl,omitempty"`
	Screenshots         []string     `json:"screenshots"`
	Movies              []SteamMovie `json:"movies"`
	Genres              []string     `json:"genres"`
	Tags                []string     `json:"tags,omitempty"`
	Developers          []string     `json:"developers"`
	Publishers          []string     `json:"publishers"`
	ReleaseDate         string       `json:"releaseDate"`
	ControllerSupport   string       `json:"controllerSupport"` // "full", "partial", "none"
	PCRequirements      string       `json:"pcRequirements"`
	MetacriticScore     int          `json:"metacriticScore"`
	ReviewScoreDesc     string       `json:"reviewScoreDesc"`
	ReviewPercent       int          `json:"reviewPercent"`
	TotalReviews        int          `json:"totalReviews"`
	TotalPositive       int          `json:"totalPositive"`
	CachedAt            int64        `json:"cachedAt"`
}

// DownloadRecord represents a tracked download task
type DownloadRecord struct {
	ID                    string `json:"id"`
	GameID                int64  `json:"gameId"`
	GameTitle             string `json:"gameTitle"`
	RemotePath            string `json:"remotePath"`
	LocalPath             string `json:"localPath"`
	TotalBytes            int64  `json:"totalBytes"`
	DownloadedBytes       int64  `json:"downloadedBytes"`
	Status                string `json:"status"` // queued, downloading, paused, completed, failed, cancelled
	ErrorMessage          string `json:"errorMessage"`
	IsTorrent             bool   `json:"isTorrent"`
	MagnetURI             string `json:"magnetUri,omitempty"`
	IsDDL                 bool   `json:"isDdl"`
	DDLHost               string `json:"ddlHost,omitempty"`
	CurrentPart           int    `json:"currentPart,omitempty"`
	TotalParts            int    `json:"totalParts,omitempty"`
	IsP2P                 bool   `json:"isP2p"`
	IsDirectory           bool   `json:"isDirectory"`
	CommunityRoomID       string `json:"communityRoomId,omitempty"`
	CommunityShareID      string `json:"communityShareId,omitempty"`
	CommunityManifestHash string `json:"communityManifestHash,omitempty"`
	ContentCategory       string `json:"contentCategory,omitempty"`
	SelectedFilesJSON     string `json:"selectedFilesJson,omitempty"`
	CreatedAt             int64  `json:"createdAt"`
	UpdatedAt             int64  `json:"updatedAt"`
}

// MissingIconItem represents an entity needing an authentic Steam game icon
type MissingIconItem struct {
	GameID int64
	AppID  int
	Title  string
}

// rowScanner abstracts sql.Row and sql.Rows Scan method
type rowScanner interface {
	Scan(dest ...any) error
}
