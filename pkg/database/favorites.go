package database

import (
	"encoding/json"
)

// SetFavorite adds or updates a game in favorites with a status and cached game data JSON
func (d *Database) SetFavorite(gameID int64, status string) error {
	return d.withWriteLock(func() error {
		// Get game entity snapshot for complete offline resilience
		var gameDataJSON string
		g, err := d.getGameByIDInternal(gameID)
		if err == nil && g != nil {
			g.FavoriteStatus = status
			if b, bErr := json.Marshal(g); bErr == nil {
				gameDataJSON = string(b)
			}
		}

		stmt := `
			INSERT INTO favorites (game_id, status, game_data, updated_at)
			VALUES (?, ?, ?, CURRENT_TIMESTAMP)
			ON CONFLICT(game_id) DO UPDATE SET
				status = excluded.status,
				game_data = CASE WHEN excluded.game_data != '' THEN excluded.game_data ELSE favorites.game_data END,
				updated_at = CURRENT_TIMESTAMP
		`
		_, err = d.db.Exec(stmt, gameID, status, gameDataJSON)
		return err
	})
}

// RemoveFavorite removes a game from favorites
func (d *Database) RemoveFavorite(gameID int64) error {
	return d.withWriteLock(func() error {
		_, err := d.db.Exec("DELETE FROM favorites WHERE game_id = ?", gameID)
		return err
	})
}

// GetFavorites returns all favorite items with full metadata (offline-first)
func (d *Database) GetFavorites() ([]FavoriteItem, error) {
	rows, err := d.db.Query(`
		SELECT game_id, status, game_data, COALESCE(added_at, ''), COALESCE(updated_at, ''),
		       COALESCE(custom_exe_path, ''), COALESCE(launch_arguments, '') 
		FROM favorites 
		ORDER BY updated_at DESC
	`)
	if err != nil {
		return make([]FavoriteItem, 0), err
	}
	defer rows.Close()

	var results []FavoriteItem
	for rows.Next() {
		var item FavoriteItem
		var gameDataJSON, addedAt, updatedAt, customExePath, launchArgs string
		if err := rows.Scan(&item.GameID, &item.Status, &gameDataJSON, &addedAt, &updatedAt, &customExePath, &launchArgs); err != nil {
			continue
		}
		item.AddedAt = addedAt
		item.UpdatedAt = updatedAt
		item.CustomExePath = customExePath
		item.LaunchArguments = launchArgs

		// Try to fetch live game data if available
		g, err := d.getGameByIDInternal(item.GameID)
		if err == nil && g != nil {
			g.FavoriteStatus = item.Status
			item.Game = *g
		} else if gameDataJSON != "" {
			var cachedGame GameEntity
			if err := json.Unmarshal([]byte(gameDataJSON), &cachedGame); err == nil {
				cachedGame.FavoriteStatus = item.Status
				item.Game = cachedGame
			}
		}
		results = append(results, item)
	}
	return results, nil
}

// SetFavoriteLaunchConfig sets custom executable path and launch parameters for a favorite game
func (d *Database) SetFavoriteLaunchConfig(gameID int64, exePath, launchArgs string) error {
	return d.withWriteLock(func() error {
		stmt := `
			UPDATE favorites 
			SET custom_exe_path = ?, launch_arguments = ?, updated_at = CURRENT_TIMESTAMP
			WHERE game_id = ?
		`
		res, err := d.db.Exec(stmt, exePath, launchArgs, gameID)
		if err != nil {
			return err
		}
		rows, _ := res.RowsAffected()
		if rows == 0 {
			var gameDataJSON string
			if g, gErr := d.getGameByIDInternal(gameID); gErr == nil && g != nil {
				g.FavoriteStatus = "planned"
				if b, bErr := json.Marshal(g); bErr == nil {
					gameDataJSON = string(b)
				}
			}
			insertStmt := `
				INSERT INTO favorites (game_id, status, game_data, custom_exe_path, launch_arguments, updated_at)
				VALUES (?, 'planned', ?, ?, ?, CURRENT_TIMESTAMP)
			`
			_, err = d.db.Exec(insertStmt, gameID, gameDataJSON, exePath, launchArgs)
			return err
		}
		return nil
	})
}

// GetFavoriteLaunchConfig returns custom_exe_path and launch_arguments for a game
func (d *Database) GetFavoriteLaunchConfig(gameID int64) (string, string, error) {
	var exePath, launchArgs string
	err := d.db.QueryRow(`
		SELECT COALESCE(custom_exe_path, ''), COALESCE(launch_arguments, '') 
		FROM favorites WHERE game_id = ?
	`, gameID).Scan(&exePath, &launchArgs)
	if err != nil {
		return "", "", err
	}
	return exePath, launchArgs, nil
}
