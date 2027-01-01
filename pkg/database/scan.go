package database

import (
	"encoding/json"
	"fmt"
	"strconv"
	"strings"
	"time"

	"gamevault/pkg/remote"
)

const gameSelectFields = `
	g.id, g.raw_name, g.clean_title, g.search_title, g.remote_path, g.size_bytes,
	g.size_display, g.is_directory, g.is_collection, g.parent_path, g.steam_appid, g.steam_synced,
	COALESCE(g.canonical_key, ''),
	COALESCE(g.source_type, 'ftp'), COALESCE(g.torrent_source, ''), COALESCE(g.uris, '[]'), COALESCE(g.upload_date, ''),
	COALESCE(g.created_at, ''), COALESCE(g.updated_at, ''),
	COALESCE(s.title, ''), COALESCE(s.short_description, ''), COALESCE(s.detailed_description, ''),
	COALESCE(s.header_image, ''), COALESCE(s.capsule_image, ''), COALESCE(s.background_image, ''),
	COALESCE(s.icon_url, ''),
	COALESCE(s.screenshots, '[]'), COALESCE(s.movies, '[]'), COALESCE(s.genres, '[]'), COALESCE(s.tags, '[]'), COALESCE(s.developers, '[]'),
	COALESCE(s.publishers, '[]'), COALESCE(s.release_date, ''), COALESCE(s.controller_support, ''),
	COALESCE(s.pc_requirements, ''), COALESCE(s.metacritic_score, 0),
	COALESCE(s.review_score_desc, ''), COALESCE(s.review_percent, 0), COALESCE(s.total_reviews, 0),
	COALESCE(f.status, '')
`

// gameSelectFieldsLite omits heavy fields (detailed_description, pc_requirements, screenshots, movies)
// shrinking JSON IPC catalog payloads by ~95% for 10,000+ items. Full details are loaded on-demand via GetGamePageDetails.
const gameSelectFieldsLite = `
	g.id, g.raw_name, g.clean_title, g.search_title, g.remote_path, g.size_bytes,
	g.size_display, g.is_directory, g.is_collection, g.parent_path, g.steam_appid, g.steam_synced,
	COALESCE(g.canonical_key, ''),
	COALESCE(g.source_type, 'ftp'), COALESCE(g.torrent_source, ''), COALESCE(g.uris, '[]'), COALESCE(g.upload_date, ''),
	COALESCE(g.created_at, ''), COALESCE(g.updated_at, ''),
	COALESCE(s.title, ''), COALESCE(s.short_description, ''),
	COALESCE(s.header_image, ''), COALESCE(s.capsule_image, ''), COALESCE(s.background_image, ''),
	COALESCE(s.icon_url, ''),
	'',
	COALESCE(s.genres, '[]'), COALESCE(s.tags, '[]'), COALESCE(s.developers, '[]'),
	COALESCE(s.publishers, '[]'), COALESCE(s.release_date, ''), COALESCE(s.controller_support, ''),
	COALESCE(s.metacritic_score, 0),
	COALESCE(s.review_score_desc, ''), COALESCE(s.review_percent, 0), COALESCE(s.total_reviews, 0),
	COALESCE(f.status, '')
`

// IsDDLURIs checks if any of the provided URIs point to HTTP/HTTPS downloads
func IsDDLURIs(uris []string) bool {
	for _, u := range uris {
		lower := strings.ToLower(strings.TrimSpace(u))
		if strings.HasPrefix(lower, "http://") || strings.HasPrefix(lower, "https://") {
			return true
		}
	}
	return false
}

// DetectHosters extracts clean hoster names from download links
func DetectHosters(uris []string) []string {
	var hosters []string
	seen := make(map[string]bool)
	for _, u := range uris {
		lower := strings.ToLower(u)
		h := ""
		switch {
		case strings.Contains(lower, "pixeldrain.com"):
			h = "PixelDrain"
		case strings.Contains(lower, "gofile.io"):
			h = "GoFile"
		case strings.Contains(lower, "fileditch"):
			h = "Fileditch"
		case strings.Contains(lower, "1fichier.com"):
			h = "1fichier"
		case strings.HasPrefix(lower, "http://") || strings.HasPrefix(lower, "https://"):
			h = "Direct"
		}
		if h != "" && !seen[h] {
			seen[h] = true
			hosters = append(hosters, h)
		}
	}
	return hosters
}

func (d *Database) scanGame(scanner rowScanner) (GameEntity, error) {
	var g GameEntity
	var isDir, isColl, synced int
	var urisJSON string
	var screenshotsJSON, moviesJSON, genresJSON, tagsJSON, devsJSON, pubsJSON string

	err := scanner.Scan(
		&g.ID, &g.RawName, &g.CleanTitle, &g.SearchTitle, &g.RemotePath, &g.SizeBytes,
		&g.SizeDisplay, &isDir, &isColl, &g.ParentPath, &g.SteamAppID, &synced,
		&g.CanonicalKey,
		&g.SourceType, &g.TorrentSource, &urisJSON, &g.UploadDate,
		&g.CreatedAt, &g.UpdatedAt,
		&g.SteamTitle, &g.ShortDescription, &g.DetailedDescription,
		&g.HeaderImage, &g.CapsuleImage, &g.BackgroundImage,
		&g.IconURL,
		&screenshotsJSON, &moviesJSON, &genresJSON, &tagsJSON, &devsJSON, &pubsJSON,
		&g.ReleaseDate, &g.ControllerSupport, &g.PCRequirements, &g.MetacriticScore,
		&g.ReviewScoreDesc, &g.ReviewPercent, &g.TotalReviews,
		&g.FavoriteStatus,
	)
	if err != nil {
		return g, err
	}

	g.IsDirectory = isDir == 1
	g.IsCollection = isColl == 1
	g.SteamSynced = synced == 1

	if g.SourceType == "" {
		g.SourceType = "ftp"
	}

	var uris []string
	if err := json.Unmarshal([]byte(urisJSON), &uris); err == nil && len(uris) > 0 {
		g.URIs = uris
		if strings.HasPrefix(uris[0], "magnet:") {
			g.MagnetURI = uris[0]
		}
		if IsDDLURIs(uris) {
			g.SourceType = "ddl"
			g.Hosters = DetectHosters(uris)
		}
	} else if strings.HasPrefix(g.RemotePath, "magnet:") {
		g.MagnetURI = g.RemotePath
	}

	if g.SourceType == "ftp" {
		if g.SizeDisplay == "Unknown" || (g.SizeBytes == 0 && g.RawName != "") || strings.Contains(g.CleanTitle, "GB") || strings.Contains(g.CleanTitle, "MB") {
			parsed := remote.ParseFolderName(g.RawName, g.RemotePath, g.IsDirectory)
			if parsed.SizeBytes > 0 {
				g.SizeBytes = parsed.SizeBytes
				g.SizeDisplay = parsed.SizeDisplay
			}
			if parsed.CleanTitle != "" {
				g.CleanTitle = parsed.CleanTitle
			}
		}
	}

	g.CleanTitle = remote.CleanDisplayTitle(g.CleanTitle)
	if g.CleanTitle == "" {
		g.CleanTitle = remote.CleanDisplayTitle(g.RawName)
	}
	if g.CanonicalKey == "" {
		g.CanonicalKey = remote.CleanCanonicalKey(g.CleanTitle)
	}
	g.SearchTitle = remote.SanitizeForSteamSearch(g.CleanTitle)

	_ = json.Unmarshal([]byte(screenshotsJSON), &g.Screenshots)
	_ = json.Unmarshal([]byte(moviesJSON), &g.Movies)
	_ = json.Unmarshal([]byte(genresJSON), &g.Genres)
	_ = json.Unmarshal([]byte(tagsJSON), &g.Tags)
	_ = json.Unmarshal([]byte(devsJSON), &g.Developers)
	_ = json.Unmarshal([]byte(pubsJSON), &g.Publishers)

	if g.CapsuleImage == "" && g.SteamAppID > 0 {
		if g.HeaderImage != "" {
			g.CapsuleImage = g.HeaderImage
		} else {
			g.CapsuleImage = fmt.Sprintf("https://shared.steamstatic.com/store_item_assets/steam/apps/%d/library_600x900.jpg", g.SteamAppID)
		}
	}
	if g.HeaderImage == "" && g.SteamAppID > 0 {
		g.HeaderImage = fmt.Sprintf("https://shared.steamstatic.com/store_item_assets/steam/apps/%d/header.jpg", g.SteamAppID)
	}
	if g.BackgroundImage == "" && g.SteamAppID > 0 {
		g.BackgroundImage = fmt.Sprintf("https://shared.steamstatic.com/store_item_assets/steam/apps/%d/page_bg_generated_v6b.jpg", g.SteamAppID)
	}

	if strings.HasPrefix(g.SteamTitle, "Steam App ") {
		g.SteamTitle = ""
	}

	return g, nil
}

func (d *Database) scanGameLite(scanner rowScanner) (GameEntity, error) {
	var g GameEntity
	var isDir, isColl, synced int
	var urisJSON string
	var screenshotsJSON, genresJSON, tagsJSON, devsJSON, pubsJSON string

	err := scanner.Scan(
		&g.ID, &g.RawName, &g.CleanTitle, &g.SearchTitle, &g.RemotePath, &g.SizeBytes,
		&g.SizeDisplay, &isDir, &isColl, &g.ParentPath, &g.SteamAppID, &synced,
		&g.CanonicalKey,
		&g.SourceType, &g.TorrentSource, &urisJSON, &g.UploadDate,
		&g.CreatedAt, &g.UpdatedAt,
		&g.SteamTitle, &g.ShortDescription,
		&g.HeaderImage, &g.CapsuleImage, &g.BackgroundImage,
		&g.IconURL,
		&screenshotsJSON,
		&genresJSON, &tagsJSON, &devsJSON, &pubsJSON,
		&g.ReleaseDate, &g.ControllerSupport,
		&g.MetacriticScore,
		&g.ReviewScoreDesc, &g.ReviewPercent, &g.TotalReviews,
		&g.FavoriteStatus,
	)
	if err != nil {
		return g, err
	}

	g.IsDirectory = isDir == 1
	g.IsCollection = isColl == 1
	g.SteamSynced = synced == 1

	if g.SourceType == "" {
		g.SourceType = "ftp"
	}

	// Fast magnet URI extraction without reflective JSON unmarshaling on every row
	if strings.HasPrefix(strings.ToLower(g.RemotePath), "magnet:") {
		g.MagnetURI = g.RemotePath
	} else if strings.HasPrefix(urisJSON, "[\"magnet:") && !strings.Contains(urisJSON, "\",\"") {
		end := strings.Index(urisJSON[2:], "\"")
		if end != -1 {
			g.MagnetURI = urisJSON[2 : 2+end]
		}
	} else if urisJSON != "" && urisJSON != "[]" && urisJSON != "null" {
		var uris []string
		if err := json.Unmarshal([]byte(urisJSON), &uris); err == nil && len(uris) > 0 {
			g.URIs = uris
			hasMagnet := false
			for _, u := range uris {
				trimmed := strings.TrimSpace(u)
				if strings.HasPrefix(strings.ToLower(trimmed), "magnet:") {
					g.MagnetURI = trimmed
					hasMagnet = true
					break
				}
			}
			if IsDDLURIs(uris) {
				g.Hosters = DetectHosters(uris)
				if !hasMagnet && g.SourceType != "torrent" {
					g.SourceType = "ddl"
				}
			}
		}
	}

	if g.SourceType == "ftp" {
		if g.SizeDisplay == "Unknown" || (g.SizeBytes == 0 && g.RawName != "") || strings.Contains(g.CleanTitle, "GB") || strings.Contains(g.CleanTitle, "MB") {
			parsed := remote.ParseFolderName(g.RawName, g.RemotePath, g.IsDirectory)
			if parsed.SizeBytes > 0 {
				g.SizeBytes = parsed.SizeBytes
				g.SizeDisplay = parsed.SizeDisplay
			}
			if parsed.CleanTitle != "" {
				g.CleanTitle = parsed.CleanTitle
			}
		}
	}

	// Avoid re-running heavy regex sweeps if titles were already processed and stored in DB
	if g.CleanTitle == "" {
		g.CleanTitle = remote.CleanDisplayTitle(g.RawName)
	}
	if g.CanonicalKey == "" {
		g.CanonicalKey = remote.CleanCanonicalKey(g.CleanTitle)
	}
	if g.SearchTitle == "" {
		g.SearchTitle = remote.SanitizeForSteamSearch(g.CleanTitle)
	}

	// Conditional fast unmarshaling: avoid reflection overhead when fields are empty or "[]"
	if screenshotsJSON != "" && screenshotsJSON != "[]" && screenshotsJSON != "null" {
		_ = json.Unmarshal([]byte(screenshotsJSON), &g.Screenshots)
	}
	if genresJSON != "" && genresJSON != "[]" && genresJSON != "null" {
		_ = json.Unmarshal([]byte(genresJSON), &g.Genres)
	}
	if tagsJSON != "" && tagsJSON != "[]" && tagsJSON != "null" {
		_ = json.Unmarshal([]byte(tagsJSON), &g.Tags)
	}
	if devsJSON != "" && devsJSON != "[]" && devsJSON != "null" {
		_ = json.Unmarshal([]byte(devsJSON), &g.Developers)
	}
	if pubsJSON != "" && pubsJSON != "[]" && pubsJSON != "null" {
		_ = json.Unmarshal([]byte(pubsJSON), &g.Publishers)
	}

	if g.CapsuleImage == "" && g.SteamAppID > 0 {
		if g.HeaderImage != "" {
			g.CapsuleImage = g.HeaderImage
		} else {
			g.CapsuleImage = fmt.Sprintf("https://shared.steamstatic.com/store_item_assets/steam/apps/%d/library_600x900.jpg", g.SteamAppID)
		}
	}
	if g.HeaderImage == "" && g.SteamAppID > 0 {
		g.HeaderImage = fmt.Sprintf("https://shared.steamstatic.com/store_item_assets/steam/apps/%d/header.jpg", g.SteamAppID)
	}
	if g.BackgroundImage == "" && g.SteamAppID > 0 {
		g.BackgroundImage = fmt.Sprintf("https://shared.steamstatic.com/store_item_assets/steam/apps/%d/page_bg_generated_v6b.jpg", g.SteamAppID)
	}

	if strings.HasPrefix(g.SteamTitle, "Steam App ") {
		g.SteamTitle = ""
	}

	// Strip heavy URI/magnet strings from lite catalog list rows once SourceType and Hosters are known.
	// Full URIs/MagnetURI/RemotePath are loaded on demand via GetGameByID / GetGamePageDetails.
	if g.SourceType == "torrent" || g.SourceType == "ddl" {
		g.MagnetURI = ""
		g.URIs = nil
		g.RemotePath = ""
	}

	return g, nil
}

func parseFlexibleDateUnix(s string) int64 {
	s = strings.TrimSpace(s)
	if s == "" {
		return 0
	}
	layouts := []string{
		time.RFC3339Nano,
		time.RFC3339,
		"2006-01-02T15:04:05",
		"2006-01-02 15:04:05",
		"2006-01-02",
		"02.01.2006",
		"02/01/2006",
		"02-01-2006",
	}
	for _, layout := range layouts {
		if t, err := time.Parse(layout, s); err == nil {
			return t.UnixNano()
		}
	}
	return 0
}

// DeduplicateGames groups duplicates of the same game, keeping the entry with richest metadata as primary
// while merging Steam metadata and populating all versions into Variants
func DeduplicateGames(games []GameEntity) []GameEntity {
	if len(games) <= 1 {
		return games
	}

	type dsu struct {
		parent []int
	}
	newDSU := func(n int) *dsu {
		p := make([]int, n)
		for i := range p {
			p[i] = i
		}
		return &dsu{parent: p}
	}
	var find func(d *dsu, i int) int
	find = func(d *dsu, i int) int {
		if d.parent[i] == i {
			return i
		}
		d.parent[i] = find(d, d.parent[i])
		return d.parent[i]
	}
	union := func(d *dsu, i, j int) {
		rootI := find(d, i)
		rootJ := find(d, j)
		if rootI != rootJ {
			d.parent[rootI] = rootJ
		}
	}

	d := newDSU(len(games))
	keyToRoot := make(map[string]int, len(games)*2)

	for i := range games {
		g := &games[i]
		var keysBuf [4]string
		keysCount := 0

		if g.SteamAppID != 0 {
			keysBuf[keysCount] = "appid:" + strconv.Itoa(g.SteamAppID)
			keysCount++
		}
		if g.SteamTitle != "" && !strings.HasPrefix(g.SteamTitle, "Steam App ") {
			stk := remote.CleanCanonicalKey(g.SteamTitle)
			if stk != "" {
				keysBuf[keysCount] = "steam:" + stk
				keysCount++
			}
		}
		kClean := g.CanonicalKey
		if kClean == "" {
			kClean = remote.CleanCanonicalKey(g.CleanTitle)
		}
		if kClean != "" {
			keysBuf[keysCount] = "title:" + kClean
			keysCount++
		}
		if g.CanonicalKey == "" {
			kSearch := remote.CleanCanonicalKey(g.SearchTitle)
			if kSearch != "" && kSearch != kClean {
				keysBuf[keysCount] = "title:" + kSearch
				keysCount++
			}
		}

		for kIdx := 0; kIdx < keysCount; kIdx++ {
			k := keysBuf[kIdx]
			if root, ok := keyToRoot[k]; ok {
				union(d, i, root)
			} else {
				keyToRoot[k] = i
			}
		}
	}

	groups := make(map[int][]GameEntity)
	var groupOrder []int
	seenRoots := make(map[int]bool)

	for i, g := range games {
		root := find(d, i)
		if !seenRoots[root] {
			seenRoots[root] = true
			groupOrder = append(groupOrder, root)
		}
		groups[root] = append(groups[root], g)
	}

	scoreGame := func(g GameEntity) int {
		score := 0
		if g.SteamAppID != 0 {
			score += 100
		}
		if g.SteamSynced {
			score += 50
		}
		if g.HeaderImage != "" {
			score += 50
		}
		if g.ShortDescription != "" {
			score += 30
		}
		if len(g.Screenshots) > 0 {
			score += 20
		}
		if g.IconURL != "" {
			score += 10
		}
		return score
	}

	result := make([]GameEntity, 0, len(groupOrder))
	for _, root := range groupOrder {
		items := groups[root]
		if len(items) == 0 {
			continue
		}

		// Find best primary game
		bestIdx := 0
		bestScore := scoreGame(items[0])
		for idx := 1; idx < len(items); idx++ {
			sc := scoreGame(items[idx])
			if sc > bestScore || (sc == bestScore && items[idx].ID > items[bestIdx].ID) {
				bestScore = sc
				bestIdx = idx
			}
		}
		primary := items[bestIdx]

		// Inherit missing metadata onto primary from siblings
		for _, item := range items {
			if primary.SteamAppID == 0 && item.SteamAppID != 0 {
				primary.SteamAppID = item.SteamAppID
				primary.SteamSynced = item.SteamSynced
				primary.SteamTitle = item.SteamTitle
				primary.ShortDescription = item.ShortDescription
				primary.DetailedDescription = item.DetailedDescription
				primary.HeaderImage = item.HeaderImage
				primary.CapsuleImage = item.CapsuleImage
				primary.BackgroundImage = item.BackgroundImage
				primary.IconURL = item.IconURL
				primary.Screenshots = item.Screenshots
				primary.Movies = item.Movies
				primary.Genres = item.Genres
				primary.Developers = item.Developers
				primary.Publishers = item.Publishers
				primary.ReleaseDate = item.ReleaseDate
				primary.ControllerSupport = item.ControllerSupport
				primary.PCRequirements = item.PCRequirements
				primary.MetacriticScore = item.MetacriticScore
				primary.ReviewScoreDesc = item.ReviewScoreDesc
				primary.ReviewPercent = item.ReviewPercent
				primary.TotalReviews = item.TotalReviews
			} else if primary.SteamAppID != 0 {
				// Complement missing rich fields if primary has partial metadata
				if primary.ShortDescription == "" && item.ShortDescription != "" {
					primary.ShortDescription = item.ShortDescription
				}
				if primary.DetailedDescription == "" && item.DetailedDescription != "" {
					primary.DetailedDescription = item.DetailedDescription
				}
				if len(primary.Screenshots) == 0 && len(item.Screenshots) > 0 {
					primary.Screenshots = item.Screenshots
				}
				if len(primary.Movies) == 0 && len(item.Movies) > 0 {
					primary.Movies = item.Movies
				}
				if len(primary.Genres) == 0 && len(item.Genres) > 0 {
					primary.Genres = item.Genres
				}
				if len(primary.Developers) == 0 && len(item.Developers) > 0 {
					primary.Developers = item.Developers
				}
				if len(primary.Publishers) == 0 && len(item.Publishers) > 0 {
					primary.Publishers = item.Publishers
				}
				if primary.ReleaseDate == "" && item.ReleaseDate != "" {
					primary.ReleaseDate = item.ReleaseDate
				}
				if primary.PCRequirements == "" && item.PCRequirements != "" {
					primary.PCRequirements = item.PCRequirements
				}
				if primary.MetacriticScore == 0 && item.MetacriticScore > 0 {
					primary.MetacriticScore = item.MetacriticScore
				}
				if primary.ReviewScoreDesc == "" && item.ReviewScoreDesc != "" {
					primary.ReviewScoreDesc = item.ReviewScoreDesc
					primary.ReviewPercent = item.ReviewPercent
					primary.TotalReviews = item.TotalReviews
				}
			}
			if primary.IconURL == "" && item.IconURL != "" {
				primary.IconURL = item.IconURL
			}
			if primary.HeaderImage == "" && item.HeaderImage != "" {
				primary.HeaderImage = item.HeaderImage
			}
			if primary.CapsuleImage == "" && item.CapsuleImage != "" {
				primary.CapsuleImage = item.CapsuleImage
			}
			if primary.BackgroundImage == "" && item.BackgroundImage != "" {
				primary.BackgroundImage = item.BackgroundImage
			}
			if primary.FavoriteStatus == "" && item.FavoriteStatus != "" {
				primary.FavoriteStatus = item.FavoriteStatus
			}
			if item.UploadDate != "" {
				if primary.UploadDate == "" || parseFlexibleDateUnix(item.UploadDate) > parseFlexibleDateUnix(primary.UploadDate) {
					primary.UploadDate = item.UploadDate
				}
			}
			if item.CreatedAt != "" {
				if primary.CreatedAt == "" || parseFlexibleDateUnix(item.CreatedAt) > parseFlexibleDateUnix(primary.CreatedAt) {
					primary.CreatedAt = item.CreatedAt
				}
			}
			if item.UpdatedAt != "" {
				if primary.UpdatedAt == "" || parseFlexibleDateUnix(item.UpdatedAt) > parseFlexibleDateUnix(primary.UpdatedAt) {
					primary.UpdatedAt = item.UpdatedAt
				}
			}
		}

		if primary.CanonicalKey == "" {
			primary.CanonicalKey = remote.CleanCanonicalKey(primary.CleanTitle)
		}

		if strings.HasPrefix(primary.SteamTitle, "Steam App ") {
			primary.SteamTitle = ""
		}

		// Build variants slice
		variants := make([]GameVariant, 0, len(items))
		seenVariants := make(map[string]bool)
		for _, item := range items {
			vKey := fmt.Sprintf("%d|%s|%d", item.ID, strings.TrimSpace(item.RawName), item.SizeBytes)
			if seenVariants[vKey] {
				continue
			}
			seenVariants[vKey] = true
			remotePath := item.RemotePath
			magnetURI := item.MagnetURI
			uris := item.URIs
			if item.SourceType == "torrent" || item.SourceType == "ddl" || strings.HasPrefix(remotePath, "magnet:") {
				remotePath = ""
				magnetURI = ""
				uris = nil
			}
			variants = append(variants, GameVariant{
				ID:            item.ID,
				RawName:       item.RawName,
				CleanTitle:    item.CleanTitle,
				SizeBytes:     item.SizeBytes,
				SizeDisplay:   item.SizeDisplay,
				SourceType:    item.SourceType,
				TorrentSource: item.TorrentSource,
				RemotePath:    remotePath,
				MagnetURI:     magnetURI,
				URIs:          uris,
				Hosters:       item.Hosters,
				UploadDate:    item.UploadDate,
				CreatedAt:     item.CreatedAt,
				UpdatedAt:     item.UpdatedAt,
				IsDirectory:   item.IsDirectory,
				SteamAppID:    item.SteamAppID,
			})
		}
		if primary.SourceType == "torrent" || primary.SourceType == "ddl" || strings.HasPrefix(primary.RemotePath, "magnet:") {
			primary.RemotePath = ""
			primary.MagnetURI = ""
			primary.URIs = nil
		}
		if len(variants) <= 1 {
			primary.Variants = make([]GameVariant, 0)
		} else {
			primary.Variants = variants
		}
		result = append(result, primary)
	}

	return result
}
