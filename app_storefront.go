package main

import (
	"math"
	"math/rand"
	"sort"
	"strings"
	"unicode"

	"gamevault/pkg/database"
)

const (
	storefrontTenGBBytes     int64 = 10 * 1024 * 1024 * 1024
	maxStorefrontCoverPool         = 16
	defaultStorefrontLimit         = 750
	maxStorefrontLimit             = 1200
	defaultCategoryDrillLimit      = 240
	maxCategoryDrillLimit          = 500
)

type storefrontCategoryDef struct {
	ID       string
	Label    string
	Keywords []string
}

var storefrontCategories = []storefrontCategoryDef{
	{ID: "rpg", Label: "RPG", Keywords: []string{"rpg", "ролевая", "ролевые", "jrpg", "action rpg", "crpg"}},
	{ID: "action", Label: "Экшен", Keywords: []string{"action", "экшен", "боевик", "shooter", "шутер", "слэшер", "hack and slash"}},
	{ID: "indie", Label: "Инди", Keywords: []string{"indie", "инди"}},
	{ID: "strategy", Label: "Стратегии", Keywords: []string{"strategy", "стратегия", "стратегии", "rts", "turn-based", "тактика", "4x"}},
	{ID: "adventure", Label: "Приключения", Keywords: []string{"adventure", "приключение", "приключения", "story rich", "сюжет"}},
	{ID: "simulation", Label: "Симуляторы", Keywords: []string{"simulation", "симулятор", "симуляторы", "sandbox", "песочница", "выживание", "survival"}},
	{ID: "horror", Label: "Хоррор", Keywords: []string{"horror", "хоррор", "ужасы", "psychological horror", "survival horror"}},
	{ID: "coop", Label: "Кооператив", Keywords: []string{"co-op", "coop", "кооператив", "multiplayer", "мультиплеер", "совместная"}},
}

// StorefrontPoolRequest describes personalization hints for building a bounded storefront candidate pool.
type StorefrontPoolRequest struct {
	FavoriteIDs       []int64  `json:"favoriteIds"`
	HistoryGameIDs    []int64  `json:"historyGameIds"`
	RecentlyViewedIDs []int64  `json:"recentlyViewedIds"`
	PreferredGenres   []string `json:"preferredGenres"`
	Limit             int      `json:"limit"`
}

// StorefrontGenreTile holds exact full-catalog counts and preview artwork for a genre tile.
type StorefrontGenreTile struct {
	ID            string   `json:"id"`
	Label         string   `json:"label"`
	Count         int      `json:"count"`
	PreviewImages []string `json:"previewImages"`
}

// StorefrontPoolResponse returns a curated subset of games plus exact full-catalog genre stats.
type StorefrontPoolResponse struct {
	Candidates []database.GameEntity `json:"candidates"`
	GenreTiles []StorefrontGenreTile `json:"genreTiles"`
	TotalGames int                   `json:"totalGames"`
}

// StorefrontCategoryResponse returns quality-sorted games for a single storefront category drilldown.
type StorefrontCategoryResponse struct {
	Title string                `json:"title"`
	Games []database.GameEntity `json:"games"`
	Total int                   `json:"total"`
}

// CatalogLookupRequest resolves specific catalog items by ID, Steam AppID, or title.
type CatalogLookupRequest struct {
	GameIDs     []int64  `json:"gameIds"`
	SteamAppIDs []int    `json:"steamAppIds"`
	Titles      []string `json:"titles"`
}

func storefrontHasValidCover(g *database.GameEntity) bool {
	if g == nil {
		return false
	}
	if g.SteamAppID > 0 {
		return true
	}
	return strings.HasPrefix(g.CapsuleImage, "http") ||
		strings.HasPrefix(g.HeaderImage, "http") ||
		strings.HasPrefix(g.BackgroundImage, "http")
}

func storefrontTitleKey(title string) string {
	if title == "" {
		return ""
	}
	var sb strings.Builder
	sb.Grow(len(title))
	for _, r := range strings.ToLower(title) {
		if unicode.IsLetter(r) || unicode.IsNumber(r) {
			sb.WriteRune(r)
		}
	}
	return sb.String()
}

func storefrontQualityScore(g *database.GameEntity) float64 {
	pct := float64(g.ReviewPercent)
	cnt := float64(g.TotalReviews)
	if cnt < 10 {
		cnt = 10
	}
	return pct*math.Log10(cnt) + float64(g.MetacriticScore)*0.5
}

func entryMatchesKeywords(e *indexedCatalogEntry, lowerKeywords []string) bool {
	if len(e.genresLower) == 0 && len(e.tagsLower) == 0 {
		return false
	}
	for _, val := range e.genresLower {
		for _, kw := range lowerKeywords {
			if strings.Contains(val, kw) {
				return true
			}
		}
	}
	for _, val := range e.tagsLower {
		for _, kw := range lowerKeywords {
			if strings.Contains(val, kw) {
				return true
			}
		}
	}
	return false
}

func entryIsGamepadFriendly(e *indexedCatalogEntry, g *database.GameEntity) bool {
	if strings.EqualFold(g.ControllerSupport, "full") {
		return true
	}
	for _, t := range e.tagsLower {
		if strings.Contains(t, "контроллер") || strings.Contains(t, "controller") || strings.Contains(t, "gamepad") {
			return true
		}
	}
	return false
}

type scoredIdx struct {
	idx     int
	primary float64
	second  int64
}

type coverScore struct {
	score float64
	img   string
}

func pushTopCover(top *[]coverScore, score float64, img string) {
	if img == "" || score < 0 {
		return
	}
	s := *top
	for i := range s {
		if s[i].img == img {
			return
		}
	}
	entry := coverScore{score: score, img: img}
	if len(s) < maxStorefrontCoverPool {
		s = append(s, entry)
		sort.Slice(s, func(i, j int) bool { return s[i].score > s[j].score })
		*top = s
		return
	}
	if score > s[len(s)-1].score {
		s[len(s)-1] = entry
		sort.Slice(s, func(i, j int) bool { return s[i].score > s[j].score })
		*top = s
	}
}

func sortScoredDesc(list []scoredIdx) {
	sort.Slice(list, func(i, j int) bool {
		if list[i].primary != list[j].primary {
			return list[i].primary > list[j].primary
		}
		return list[i].second > list[j].second
	})
}

// GetStorefrontPool builds a bounded curated candidate set for the Storefront and Big Picture catalog
// along with exact full-catalog genre tile statistics so the frontend never needs all 17k+ games in RAM.
func (a *App) GetStorefrontPool(req StorefrontPoolRequest) (StorefrontPoolResponse, error) {
	limit := req.Limit
	if limit <= 0 {
		limit = defaultStorefrontLimit
	} else if limit > maxStorefrontLimit {
		limit = maxStorefrontLimit
	}

	idx, err := a.getCatalogScopeIndex("all")
	if err != nil {
		return StorefrontPoolResponse{
			Candidates: []database.GameEntity{},
			GenreTiles: []StorefrontGenreTile{},
		}, err
	}

	type catBucket struct {
		def     storefrontCategoryDef
		count   int
		top     []coverScore
		members []scoredIdx
	}

	buckets := make([]catBucket, len(storefrontCategories))
	for i, def := range storefrontCategories {
		buckets[i] = catBucket{def: def}
	}

	prefGenres := make([]string, 0, len(req.PreferredGenres))
	for _, pg := range req.PreferredGenres {
		if lp := strings.ToLower(strings.TrimSpace(pg)); lp != "" {
			prefGenres = append(prefGenres, lp)
		}
	}
	var prefMembers []scoredIdx

	recent := make([]scoredIdx, 0, len(idx.entries))
	quality := make([]scoredIdx, 0, len(idx.entries))
	topRated := make([]scoredIdx, 0, 512)
	hiddenGems := make([]scoredIdx, 0, 512)
	gamepad := make([]scoredIdx, 0, 512)
	compact := make([]scoredIdx, 0, 512)

	for i := range idx.entries {
		e := &idx.entries[i]
		g := &idx.games[e.gameIdx]
		if gameDisplayTitleGo(g) == "" || !storefrontHasValidCover(g) {
			continue
		}

		qs := storefrontQualityScore(g)
		recent = append(recent, scoredIdx{idx: i, primary: float64(e.updatedTimeMs), second: g.ID})
		quality = append(quality, scoredIdx{idx: i, primary: qs, second: e.updatedTimeMs})

		if g.ReviewPercent >= 80 && g.TotalReviews >= 50 {
			cnt := g.TotalReviews
			if cnt > 500 {
				cnt = 500
			}
			topRated = append(topRated, scoredIdx{idx: i, primary: float64(g.ReviewPercent*1000 + cnt), second: g.ID})
		}
		if g.ReviewPercent >= 85 && g.TotalReviews >= 30 && g.TotalReviews <= 2500 {
			meta := g.MetacriticScore
			if meta > 100 {
				meta = 100
			}
			hiddenGems = append(hiddenGems, scoredIdx{idx: i, primary: float64(g.ReviewPercent*10 + meta), second: int64(g.TotalReviews)})
		}
		if entryIsGamepadFriendly(e, g) {
			gamepad = append(gamepad, scoredIdx{idx: i, primary: qs, second: e.updatedTimeMs})
		}
		if g.SizeBytes > 0 && g.SizeBytes <= storefrontTenGBBytes {
			good := 0.0
			if g.ReviewPercent >= 75 {
				good = 1e9
			}
			compact = append(compact, scoredIdx{idx: i, primary: good + qs, second: e.updatedTimeMs})
		}

		if len(e.genresLower) > 0 || len(e.tagsLower) > 0 {
			img := g.HeaderImage
			if img == "" {
				img = g.CapsuleImage
			}
			if img == "" {
				img = g.BackgroundImage
			}
			for bIdx := range buckets {
				if !entryMatchesKeywords(e, buckets[bIdx].def.Keywords) {
					continue
				}
				buckets[bIdx].count++
				if img != "" {
					pushTopCover(&buckets[bIdx].top, qs, img)
				}
				buckets[bIdx].members = append(buckets[bIdx].members, scoredIdx{idx: i, primary: qs, second: e.updatedTimeMs})
			}
			if len(prefGenres) > 0 && entryMatchesKeywords(e, prefGenres) {
				prefMembers = append(prefMembers, scoredIdx{idx: i, primary: qs, second: e.updatedTimeMs})
			}
		}
	}

	sortScoredDesc(recent)
	sortScoredDesc(quality)
	sortScoredDesc(topRated)
	sortScoredDesc(hiddenGems)
	sortScoredDesc(gamepad)
	sortScoredDesc(compact)
	sortScoredDesc(prefMembers)

	// Finalize exact full-catalog genre tiles with unique leading cover selection.
	usedCovers := make(map[string]struct{}, len(buckets))
	genreTiles := make([]StorefrontGenreTile, len(buckets))
	rng := rand.New(rand.NewSource(42))
	for i := range buckets {
		b := &buckets[i]
		pool := make([]coverScore, len(b.top))
		copy(pool, b.top)
		if len(pool) > 1 {
			rng.Shuffle(len(pool), func(a, c int) {
				pool[a], pool[c] = pool[c], pool[a]
			})
		}
		uniqueIdx := -1
		for pIdx, item := range pool {
			if _, exists := usedCovers[item.img]; !exists {
				uniqueIdx = pIdx
				break
			}
		}
		if uniqueIdx > 0 {
			picked := pool[uniqueIdx]
			copy(pool[1:uniqueIdx+1], pool[0:uniqueIdx])
			pool[0] = picked
		}
		previews := make([]string, len(pool))
		for pIdx, item := range pool {
			previews[pIdx] = item.img
		}
		if len(previews) > 0 {
			usedCovers[previews[0]] = struct{}{}
		}
		genreTiles[i] = StorefrontGenreTile{
			ID:            b.def.ID,
			Label:         b.def.Label,
			Count:         b.count,
			PreviewImages: previews,
		}
	}

	selected := make([]int, 0, limit)
	seen := make(map[int]struct{}, limit)
	addEntry := func(entryIdx int) {
		if len(selected) >= limit {
			return
		}
		if _, exists := seen[entryIdx]; exists {
			return
		}
		seen[entryIdx] = struct{}{}
		selected = append(selected, entryIdx)
	}
	addIDs := func(ids []int64) {
		for _, id := range ids {
			if id <= 0 {
				continue
			}
			if eIdx, ok := idx.byID[id]; ok {
				addEntry(eIdx)
			}
		}
	}
	addTop := func(list []scoredIdx, maxN int) {
		if maxN > len(list) {
			maxN = len(list)
		}
		for i := 0; i < maxN; i++ {
			addEntry(list[i].idx)
		}
	}

	// 1. User-signal anchors first so personalized shelves always have full context.
	addIDs(req.FavoriteIDs)
	addIDs(req.HistoryGameIDs)
	addIDs(req.RecentlyViewedIDs)

	// 2. Primary storefront buckets.
	addTop(quality, 220)
	addTop(recent, 120)
	addTop(topRated, 100)
	addTop(hiddenGems, 100)
	addTop(gamepad, 80)
	addTop(compact, 80)

	// 3. Per-category and preferred-genre guarantees.
	addTop(prefMembers, 40)
	for i := range buckets {
		sortScoredDesc(buckets[i].members)
		addTop(buckets[i].members, 40)
	}

	candidates := make([]database.GameEntity, len(selected))
	for i, eIdx := range selected {
		candidates[i] = idx.games[idx.entries[eIdx].gameIdx]
	}

	return StorefrontPoolResponse{
		Candidates: candidates,
		GenreTiles: genreTiles,
		TotalGames: len(idx.games),
	}, nil
}

// QueryStorefrontCategory returns deduplicated quality-sorted games matching a category ID or label across the full catalog.
func (a *App) QueryStorefrontCategory(categoryIDOrLabel string, limit int) (StorefrontCategoryResponse, error) {
	if limit <= 0 {
		limit = defaultCategoryDrillLimit
	} else if limit > maxCategoryDrillLimit {
		limit = maxCategoryDrillLimit
	}

	needle := strings.TrimSpace(categoryIDOrLabel)
	needleLower := strings.ToLower(needle)
	title := needle
	var keywords []string

	for _, def := range storefrontCategories {
		if strings.EqualFold(def.ID, needle) || strings.EqualFold(def.Label, needle) {
			title = def.Label
			keywords = def.Keywords
			break
		}
	}
	if len(keywords) == 0 && needleLower != "" {
		keywords = []string{needleLower}
	}

	idx, err := a.getCatalogScopeIndex("all")
	if err != nil {
		return StorefrontCategoryResponse{Title: title, Games: []database.GameEntity{}}, err
	}
	if len(keywords) == 0 {
		return StorefrontCategoryResponse{Title: title, Games: []database.GameEntity{}}, nil
	}

	matched := make([]scoredIdx, 0, 256)
	for i := range idx.entries {
		e := &idx.entries[i]
		g := &idx.games[e.gameIdx]
		if !storefrontHasValidCover(g) {
			continue
		}
		if entryMatchesKeywords(e, keywords) {
			matched = append(matched, scoredIdx{
				idx:     i,
				primary: storefrontQualityScore(g),
				second:  e.updatedTimeMs,
			})
		}
	}
	sortScoredDesc(matched)

	seenKeys := make(map[string]struct{}, limit)
	out := make([]database.GameEntity, 0, min(limit, len(matched)))
	totalUnique := 0
	for _, m := range matched {
		g := &idx.games[idx.entries[m.idx].gameIdx]
		tk := storefrontTitleKey(gameDisplayTitleGo(g))
		if tk != "" {
			if _, exists := seenKeys[tk]; exists {
				continue
			}
			seenKeys[tk] = struct{}{}
		}
		totalUnique++
		if len(out) < limit {
			out = append(out, *g)
		}
	}

	return StorefrontCategoryResponse{
		Title: title,
		Games: out,
		Total: totalUnique,
	}, nil
}

// LookupCatalogGames resolves a small list of games by ID, Steam AppID, or title without sending the full catalog to WebView2.
func (a *App) LookupCatalogGames(req CatalogLookupRequest) ([]database.GameEntity, error) {
	if len(req.GameIDs) == 0 && len(req.SteamAppIDs) == 0 && len(req.Titles) == 0 {
		return []database.GameEntity{}, nil
	}

	idx, err := a.getCatalogScopeIndex("all")
	if err != nil {
		return []database.GameEntity{}, err
	}

	seen := make(map[int]struct{}, len(req.GameIDs)+len(req.SteamAppIDs)+len(req.Titles))
	out := make([]database.GameEntity, 0, len(req.GameIDs)+len(req.SteamAppIDs))
	add := func(entryIdx int) {
		if entryIdx < 0 || entryIdx >= len(idx.entries) {
			return
		}
		if _, exists := seen[entryIdx]; exists {
			return
		}
		seen[entryIdx] = struct{}{}
		out = append(out, idx.games[idx.entries[entryIdx].gameIdx])
	}

	for _, id := range req.GameIDs {
		if id > 0 {
			if eIdx, ok := idx.byID[id]; ok {
				add(eIdx)
			}
		}
	}

	if len(req.SteamAppIDs) > 0 {
		wantAppIDs := make(map[int]struct{}, len(req.SteamAppIDs))
		for _, aid := range req.SteamAppIDs {
			if aid > 0 {
				wantAppIDs[aid] = struct{}{}
			}
		}
		if len(wantAppIDs) > 0 {
			for i := range idx.entries {
				aid := idx.games[idx.entries[i].gameIdx].SteamAppID
				if aid > 0 {
					if _, ok := wantAppIDs[aid]; ok {
						add(i)
					}
				}
			}
		}
	}

	if len(req.Titles) > 0 {
		wantTitles := make(map[string]struct{}, len(req.Titles))
		for _, t := range req.Titles {
			if key := storefrontTitleKey(t); key != "" {
				wantTitles[key] = struct{}{}
			}
		}
		if len(wantTitles) > 0 {
			for i := range idx.entries {
				e := &idx.entries[i]
				g := &idx.games[e.gameIdx]
				tk := storefrontTitleKey(gameDisplayTitleGo(g))
				if tk != "" {
					if _, ok := wantTitles[tk]; ok {
						add(i)
						continue
					}
				}
				if g.SteamTitle != "" {
					if stk := storefrontTitleKey(g.SteamTitle); stk != "" {
						if _, ok := wantTitles[stk]; ok {
							add(i)
						}
					}
				}
			}
		}
	}

	return out, nil
}
