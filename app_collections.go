package main

import (
	"gamevault/pkg/appevents"
	"fmt"

	"gamevault/pkg/collections"
	"gamevault/pkg/database"
)

// GetFavorites returns all saved favorite games with their metadata
func (a *App) GetFavorites() ([]database.FavoriteItem, error) {
	if a.db == nil {
		return nil, fmt.Errorf("database not initialized")
	}
	return a.db.GetFavorites()
}

// SetFavoriteStatus sets or updates the backlog status for a game (planned, playing, completed)
func (a *App) SetFavoriteStatus(gameID int64, status string) error {
	if a.db == nil {
		return fmt.Errorf("database not initialized")
	}
	err := a.db.SetFavorite(gameID, status)
	if err == nil {
		a.updateCachedFavoriteStatus(gameID, status)
		a.emitEvent(appevents.FavoritesUpdated, map[string]interface{}{
			"gameId": gameID,
			"status": status,
		})
	}
	return err
}

// RemoveFromFavorites removes a game from favorites
func (a *App) RemoveFromFavorites(gameID int64) error {
	if a.db == nil {
		return fmt.Errorf("database not initialized")
	}
	err := a.db.RemoveFavorite(gameID)
	if err == nil {
		a.updateCachedFavoriteStatus(gameID, "")
		a.emitEvent(appevents.FavoritesUpdated, map[string]interface{}{
			"gameId":  gameID,
			"status":  "",
			"removed": true,
		})
	}
	return err
}

// GetStopGameCompilations retrieves a paginated list of compilations from StopGame
func (a *App) GetStopGameCompilations(sort string, page int) (*collections.CompilationsResponse, error) {
	if a.collectionsService == nil {
		return nil, fmt.Errorf("collections service not initialized")
	}
	return a.collectionsService.FetchCompilations(sort, page)
}

// GetStopGameCompilationDetail retrieves a single compilation with full games list and library matching
func (a *App) GetStopGameCompilationDetail(id string, forceRefresh bool) (*collections.CompilationDetail, error) {
	if a.collectionsService == nil {
		return nil, fmt.Errorf("collections service not initialized")
	}
	return a.collectionsService.FetchCompilationDetail(id, forceRefresh)
}
