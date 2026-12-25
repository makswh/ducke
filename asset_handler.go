package main

import (
	"encoding/json"
	"net/http"
	"strconv"
	"strings"

	"github.com/wailsapp/wails/v3/pkg/application"
)

// AssetHandler implements http.Handler for streaming large data directly to WebView2
// completely bypassing IPC message payload limits.
// It is kept separate from App so Wails does not treat it as an exported IPC method.
type AssetHandler struct {
	app *App
}

func NewAssetHandler(app *App) *AssetHandler {
	return &AssetHandler{app: app}
}

// Middleware intercepts /api/torrent-catalog and /api/steam-image before the default AssetServer handler
// and delegates all other requests to next.
func (h *AssetHandler) Middleware() application.Middleware {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if strings.HasPrefix(r.URL.Path, "/api/torrent-catalog") || strings.HasPrefix(r.URL.Path, "/api/steam-image") {
				h.ServeHTTP(w, r)
				return
			}
			next.ServeHTTP(w, r)
		})
	}
}

func (h *AssetHandler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if strings.HasPrefix(r.URL.Path, "/api/steam-image") {
		if h.app == nil || h.app.steamImageCache == nil {
			http.NotFound(w, r)
			return
		}
		rawURL := r.URL.Query().Get("url")
		if rawURL == "" {
			http.Error(w, "missing url parameter", http.StatusBadRequest)
			return
		}
		appID, _ := strconv.Atoi(r.URL.Query().Get("appId"))
		kind := r.URL.Query().Get("kind")
		data, mimeType, err := h.app.steamImageCache.GetOrFetch(r.Context(), rawURL, appID, kind)
		if err != nil || len(data) == 0 {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Type", mimeType)
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("Content-Security-Policy", "default-src 'none'")
		w.Header().Set("Cache-Control", "public, max-age=86400")
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write(data)
		return
	}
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
