package database

import (
	"database/sql"
	"fmt"
	"strings"

	"gamevault/pkg/remote"
)

// UpsertGames updates or inserts remote game records
func (d *Database) UpsertGames(items []remote.RemoteItem) error {
	return d.withWriteTx(func(tx *sql.Tx) error {
		stmt, err := tx.Prepare(`
		INSERT INTO games (
			raw_name, clean_title, search_title, canonical_key, remote_path, size_bytes, size_display,
			is_directory, is_collection, parent_path, updated_at
		) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, CURRENT_TIMESTAMP)
		ON CONFLICT(remote_path) DO UPDATE SET
			raw_name = excluded.raw_name,
			clean_title = excluded.clean_title,
			search_title = excluded.search_title,
			canonical_key = excluded.canonical_key,
			size_bytes = excluded.size_bytes,
			size_display = excluded.size_display,
			is_directory = excluded.is_directory,
			is_collection = excluded.is_collection,
			parent_path = excluded.parent_path,
			updated_at = CURRENT_TIMESTAMP
	`)
	if err != nil {
		return err
	}
	defer stmt.Close()

	for _, item := range items {
		isDir := 0
		if item.IsDirectory {
			isDir = 1
		}
		isColl := 0
		if item.IsCollection {
			isColl = 1
		}

		canonicalKey := remote.CleanCanonicalKey(item.CleanTitle)
		_, err := stmt.Exec(
			item.RawName,
			item.CleanTitle,
			item.SearchTitle,
			canonicalKey,
			item.RemotePath,
			item.SizeBytes,
			item.SizeDisplay,
			isDir,
			isColl,
			item.ParentPath,
		)
		if err != nil {
			return err
		}
	}

	return nil
	})
}

// ReplaceRemoteGames replaces remote repository games with new scanned items, keeping favorites safe
func (d *Database) ReplaceRemoteGames(items []remote.RemoteItem) error {
	return d.withWriteTx(func(tx *sql.Tx) error {
		// Clear previous remote games that are not in favorites
		_, err := tx.Exec(`DELETE FROM games WHERE (source_type IS NULL OR source_type = '' OR source_type = 'ftp') AND id NOT IN (SELECT game_id FROM favorites)`)
		if err != nil {
			return err
		}

		stmt, err := tx.Prepare(`
		INSERT INTO games (
			raw_name, clean_title, search_title, canonical_key, remote_path, size_bytes, size_display,
			is_directory, is_collection, parent_path, updated_at
		) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, CURRENT_TIMESTAMP)
		ON CONFLICT(remote_path) DO UPDATE SET
			raw_name = excluded.raw_name,
			clean_title = excluded.clean_title,
			search_title = excluded.search_title,
			canonical_key = excluded.canonical_key,
			size_bytes = excluded.size_bytes,
			size_display = excluded.size_display,
			is_directory = excluded.is_directory,
			is_collection = excluded.is_collection,
			parent_path = excluded.parent_path,
			updated_at = CURRENT_TIMESTAMP
	`)
	if err != nil {
		return err
	}
	defer stmt.Close()

	for _, item := range items {
		isDir := 0
		if item.IsDirectory {
			isDir = 1
		}
		isColl := 0
		if item.IsCollection {
			isColl = 1
		}

		canonicalKey := remote.CleanCanonicalKey(item.CleanTitle)
		_, err := stmt.Exec(
			item.RawName,
			item.CleanTitle,
			item.SearchTitle,
			canonicalKey,
			item.RemotePath,
			item.SizeBytes,
			item.SizeDisplay,
			isDir,
			isColl,
			item.ParentPath,
		)
		if err != nil {
			return err
		}
	}

	return nil
	})
}

// ResetInvalidSteamMatches clears false steam matches (e.g. Assassins Guild)
func (d *Database) ResetInvalidSteamMatches() error {
	return d.withWriteLock(func() error {
		_, err := d.db.Exec(`
			UPDATE games 
			SET steam_appid = 0, steam_synced = 0 
			WHERE id IN (
				SELECT g.id FROM games g
				JOIN steam_metadata s ON g.steam_appid = s.appid
				WHERE s.title = 'Assassins Guild' AND g.clean_title NOT LIKE '%Assassins Guild%'
			)
		`)
		return err
	})
}

// GetAllGames returns all FTP games with joined Steam metadata
func (d *Database) GetAllGames() ([]GameEntity, error) {
	query := `
		SELECT ` + gameSelectFieldsLite + `
		FROM games g
		LEFT JOIN steam_metadata s ON g.steam_appid = s.appid AND g.steam_appid != 0
		LEFT JOIN favorites f ON g.id = f.game_id
		WHERE g.source_type = 'ftp' OR g.source_type = '' OR g.source_type IS NULL
		ORDER BY g.id DESC
	`

	rows, err := d.db.Query(query)
	if err != nil {
		return make([]GameEntity, 0), err
	}
	defer rows.Close()

	games := make([]GameEntity, 0)
	for rows.Next() {
		g, err := d.scanGameLite(rows)
		if err != nil {
			return nil, err
		}
		games = append(games, g)
	}

	return DeduplicateGames(games), nil
}

// GetFtpGamesCount returns the total number of FTP games in the database.
func (d *Database) GetFtpGamesCount() (int, error) {
	var count int
	err := d.db.QueryRow(`
		SELECT COUNT(*)
		FROM games
		WHERE source_type = 'ftp' OR source_type = '' OR source_type IS NULL
	`).Scan(&count)
	if err != nil {
		return 0, err
	}
	return count, nil
}

// GetGameByID returns a single game entity with full details (FTP or Torrent)
func (d *Database) GetGameByID(id int64) (*GameEntity, error) {
	return d.getGameByIDInternal(id)
}

func (d *Database) getGameByIDInternal(id int64) (*GameEntity, error) {
	if id <= 0 {
		return nil, nil
	}

	query := `
		SELECT ` + gameSelectFields + `
		FROM games g
		LEFT JOIN steam_metadata s ON g.steam_appid = s.appid AND g.steam_appid != 0
		LEFT JOIN favorites f ON g.id = f.game_id
		WHERE g.id = ?
	`

	row := d.db.QueryRow(query, id)
	g, err := d.scanGame(row)
	if err != nil {
		if err == sql.ErrNoRows {
			// Fallback: check if id is actually a steam_appid (e.g. 1459843)
			var fallbackID int64
			if errFb := d.db.QueryRow(`SELECT id FROM games WHERE steam_appid = ? ORDER BY id DESC LIMIT 1`, id).Scan(&fallbackID); errFb == nil && fallbackID > 0 {
				return d.getGameByIDInternal(fallbackID)
			}
			return nil, nil
		}
		return nil, err
	}

	// Attach duplicate variants for selection in UI
	canonicalKey := remote.CleanCanonicalKey(g.CleanTitle)
	if canonicalKey == "" {
		canonicalKey = g.SearchTitle
	}

	var vQuery string
	var args []interface{}
	if g.SteamAppID != 0 {
		vQuery = `SELECT ` + gameSelectFields + ` FROM games g LEFT JOIN steam_metadata s ON g.steam_appid = s.appid AND g.steam_appid != 0 LEFT JOIN favorites f ON g.id = f.game_id WHERE g.steam_appid = ? OR (g.search_title = ? AND g.search_title != '') ORDER BY g.id DESC`
		args = []interface{}{g.SteamAppID, g.SearchTitle}
	} else if g.SearchTitle != "" {
		vQuery = `SELECT ` + gameSelectFields + ` FROM games g LEFT JOIN steam_metadata s ON g.steam_appid = s.appid AND g.steam_appid != 0 LEFT JOIN favorites f ON g.id = f.game_id WHERE g.search_title = ? ORDER BY g.id DESC`
		args = []interface{}{g.SearchTitle}
	}

	if vQuery != "" {
		if vRows, vErr := d.db.Query(vQuery, args...); vErr == nil {
			var siblingGames []GameEntity
			for vRows.Next() {
				if sg, sgErr := d.scanGame(vRows); sgErr == nil {
					sKey := remote.CleanCanonicalKey(sg.CleanTitle)
					sameAppID := g.SteamAppID != 0 && sg.SteamAppID == g.SteamAppID
					sameKey := canonicalKey != "" && (sKey == canonicalKey || remote.CleanCanonicalKey(sg.SearchTitle) == canonicalKey)
					sameSteamTitle := g.SteamTitle != "" && !strings.HasPrefix(g.SteamTitle, "Steam App ") &&
						remote.CleanCanonicalKey(sg.SteamTitle) == remote.CleanCanonicalKey(g.SteamTitle)
					if sameAppID || sameKey || sameSteamTitle {
						siblingGames = append(siblingGames, sg)
					}
				}
			}
			vRows.Close()

			if len(siblingGames) > 1 {
				variants := make([]GameVariant, 0, len(siblingGames))
				seenVariants := make(map[string]bool)
				for _, item := range siblingGames {
					key := fmt.Sprintf("%s|%d", strings.TrimSpace(item.RawName), item.SizeBytes)
					if seenVariants[key] {
						continue
					}
					seenVariants[key] = true
					remotePath := item.RemotePath
					magnetURI := item.MagnetURI
					if item.SourceType == "torrent" || strings.HasPrefix(remotePath, "magnet:") {
						remotePath = ""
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
						URIs:          item.URIs,
						Hosters:       item.Hosters,
						UploadDate:    item.UploadDate,
						CreatedAt:     item.CreatedAt,
						UpdatedAt:     item.UpdatedAt,
						IsDirectory:   item.IsDirectory,
						SteamAppID:    item.SteamAppID,
					})
				}
				g.Variants = variants
			}
		}
	}

	return &g, nil
}
