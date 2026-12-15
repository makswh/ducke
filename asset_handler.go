package main

import (
	"encoding/json"
	"net/http"
	"strings"
)

// AssetHandler implements http.Handler for streaming large data directly to WebView2
// completely bypassing Windows ExecuteScript IPC message payload limits.
// It is kept separate from App so Wails does not treat it as an exported IPC method.
type AssetHandler struct {
	app *App
}

func NewAssetHandler(app *App) *AssetHandler {
	return &AssetHandler{app: app}
}

func (h *AssetHandler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if strings.HasPrefix(r.URL.Path, "/api/torrent-catalog") {
		w.Header().Set("Content-Type", "application/json; charset=utf-8")
		w.Header().Set("Access-Control-Allow-Origin", "*")
		w.Header().Set("Cache-Control", "no-cache")

		forceRefresh := r.URL.Query().Get("refresh") == "1"

		games, err := h.app.GetTorrentCatalog(forceRefresh)
		if err != nil {
			http.Error(w, err.Error(), http.StatusInternalServerError)
			return
		}

		_ = json.NewEncoder(w).Encode(games)
		return
	}
	http.NotFound(w, r)
}
