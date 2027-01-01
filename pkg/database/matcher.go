package database

import (
	"strconv"
	"strings"
	"time"

	"gamevault/pkg/title"
)

// GetStopGameCache retrieves cached JSON if updated_at is within maxAge
func (d *Database) GetStopGameCache(key string, maxAge time.Duration) (string, bool) {
	minTimestamp := time.Now().Add(-maxAge).Unix()
	var jsonStr string
	err := d.db.QueryRow(`
		SELECT response_json FROM stopgame_cache
		WHERE cache_key = ? AND updated_at >= ?
	`, key, minTimestamp).Scan(&jsonStr)
	if err != nil {
		return "", false
	}
	return jsonStr, true
}

// SetStopGameCache stores JSON in stopgame_cache
func (d *Database) SetStopGameCache(key string, responseJSON string) error {
	return d.withWriteLock(func() error {
		_, err := d.db.Exec(`
			INSERT INTO stopgame_cache (cache_key, response_json, updated_at)
			VALUES (?, ?, ?)
			ON CONFLICT(cache_key) DO UPDATE SET
				response_json = excluded.response_json,
				updated_at = excluded.updated_at
		`, key, responseJSON, time.Now().Unix())
		return err
	})
}

// LibraryMatcher holds indexed pointers for fast, memory-efficient external game title matching
type LibraryMatcher struct {
	canonicalMap     map[string]*GameEntity
	baseCanonicalMap map[string]*GameEntity
	cleanTitleMap    map[string]*GameEntity
	steamTitleMap    map[string]*GameEntity
	firstTokenMap    map[string][]*GameEntity
	appIDMap         map[int]*GameEntity
	lastBuilt        time.Time
}

func matcherPriorityScore(g *GameEntity) int {
	score := 0
	if g.SteamAppID > 0 {
		score += 100
	}
	if g.SteamSynced {
		score += 50
	}
	if g.HeaderImage != "" {
		score += 30
	}
	return score
}

func putBestMatch(m map[string]*GameEntity, key string, g *GameEntity) {
	if key == "" {
		return
	}
	if cur, exists := m[key]; !exists || matcherPriorityScore(g) > matcherPriorityScore(cur) {
		m[key] = g
	}
}

// InvalidateLibraryMatcher clears the cached in-memory matcher so it will rebuild on next query
func (d *Database) InvalidateLibraryMatcher() {
	d.matcherMu.Lock()
	d.matcher = nil
	d.matcherMu.Unlock()
}

func (d *Database) ensureMatcher() *LibraryMatcher {
	d.matcherMu.RLock()
	m := d.matcher
	if m != nil && time.Since(m.lastBuilt) < 15*time.Minute {
		d.matcherMu.RUnlock()
		return m
	}
	d.matcherMu.RUnlock()

	d.matcherMu.Lock()
	defer d.matcherMu.Unlock()

	if d.matcher != nil && time.Since(d.matcher.lastBuilt) < 15*time.Minute {
		return d.matcher
	}

	newMatcher := &LibraryMatcher{
		canonicalMap:     make(map[string]*GameEntity),
		baseCanonicalMap: make(map[string]*GameEntity),
		cleanTitleMap:    make(map[string]*GameEntity),
		steamTitleMap:    make(map[string]*GameEntity),
		firstTokenMap:    make(map[string][]*GameEntity),
		appIDMap:         make(map[int]*GameEntity),
		lastBuilt:        time.Now(),
	}

	rows, err := d.db.Query(`
		SELECT ` + gameSelectFieldsLite + `
		FROM games g
		LEFT JOIN steam_metadata s ON g.steam_appid = s.appid AND g.steam_appid != 0
		LEFT JOIN favorites f ON g.id = f.game_id
		ORDER BY g.id DESC
	`)
	if err == nil {
		defer rows.Close()
		for rows.Next() {
			if g, err := d.scanGameLite(rows); err == nil {
				gp := &g
				if gp.SteamAppID > 0 {
					if cur, exists := newMatcher.appIDMap[gp.SteamAppID]; !exists || matcherPriorityScore(gp) > matcherPriorityScore(cur) {
						newMatcher.appIDMap[gp.SteamAppID] = gp
					}
				}

				cKey := title.CanonicalKey(gp.CleanTitle)
				if cKey == "" {
					cKey = gp.CanonicalKey
				}
				if gp.CanonicalKey != "" && gp.CanonicalKey != cKey {
					putBestMatch(newMatcher.canonicalMap, gp.CanonicalKey, gp)
				}
				putBestMatch(newMatcher.canonicalMap, cKey, gp)

				if cKey != "" {
					arabicKey := title.ConvertRomanNumerals(cKey, true)
					if arabicKey != cKey {
						putBestMatch(newMatcher.canonicalMap, arabicKey, gp)
					}
					fields := strings.Fields(cKey)
					if len(fields) > 0 {
						tok := fields[0]
						if len(newMatcher.firstTokenMap[tok]) < 40 {
							newMatcher.firstTokenMap[tok] = append(newMatcher.firstTokenMap[tok], gp)
						}
					}
				}

				baseKey := title.CanonicalKey(title.SanitizeBaseTitle(gp.CleanTitle))
				if baseKey != "" {
					putBestMatch(newMatcher.baseCanonicalMap, baseKey, gp)
				}

				cleanLower := strings.ToLower(strings.TrimSpace(gp.CleanTitle))
				putBestMatch(newMatcher.cleanTitleMap, cleanLower, gp)

				steamLower := strings.ToLower(strings.TrimSpace(gp.SteamTitle))
				if steamLower != "" {
					putBestMatch(newMatcher.steamTitleMap, steamLower, gp)
					sKey := title.CanonicalKey(gp.SteamTitle)
					putBestMatch(newMatcher.canonicalMap, sKey, gp)
					sArabic := title.ConvertRomanNumerals(sKey, true)
					if sArabic != sKey {
						putBestMatch(newMatcher.canonicalMap, sArabic, gp)
					}
				}

				if gp.SearchTitle != "" && gp.SearchTitle != gp.CleanTitle {
					sKey := title.CanonicalKey(gp.SearchTitle)
					putBestMatch(newMatcher.canonicalMap, sKey, gp)
					putBestMatch(newMatcher.cleanTitleMap, strings.ToLower(strings.TrimSpace(gp.SearchTitle)), gp)
				}
			}
		}
	}

	d.matcher = newMatcher
	return newMatcher
}

// MatchLibraryGame matches an external game title against Ducke's library using multi-index lookup and fuzzy token fallback.
func (d *Database) MatchLibraryGame(rawTitle string) *GameEntity {
	m := d.ensureMatcher()
	if m == nil {
		return nil
	}

	trimmed := strings.TrimSpace(rawTitle)
	if trimmed == "" {
		return nil
	}

	// 0. Direct AppID match if title is numeric
	if appID, err := strconv.Atoi(trimmed); err == nil && appID > 0 {
		if g, ok := m.appIDMap[appID]; ok {
			res := *g
			return &res
		}
	}

	// 1. Exact canonical key and Roman<->Arabic variant
	cKey := title.CanonicalKey(trimmed)
	if cKey != "" {
		if g, ok := m.canonicalMap[cKey]; ok {
			res := *g
			return &res
		}
		arabicKey := title.ConvertRomanNumerals(cKey, true)
		if arabicKey != cKey {
			if g, ok := m.canonicalMap[arabicKey]; ok {
				res := *g
				return &res
			}
		}
	}

	// 2. Exact lowercase cleanTitle / steamTitle match
	lower := strings.ToLower(trimmed)
	if g, ok := m.cleanTitleMap[lower]; ok {
		res := *g
		return &res
	}
	if g, ok := m.steamTitleMap[lower]; ok {
		res := *g
		return &res
	}

	// 3. Bilingual parts / transliteration fallback
	if cyr, lat := title.ExtractBilingualParts(trimmed); lat != "" || cyr != "" {
		if latKey := title.CanonicalKey(lat); latKey != "" {
			if g, ok := m.canonicalMap[latKey]; ok {
				res := *g
				return &res
			}
		}
		if cyrKey := title.CanonicalKey(cyr); cyrKey != "" {
			if g, ok := m.canonicalMap[cyrKey]; ok {
				res := *g
				return &res
			}
		}
	}
	if tr := title.TransliterateCyrillicToLatin(trimmed); tr != "" {
		trKey := title.CanonicalKey(tr)
		if g, ok := m.canonicalMap[trKey]; ok {
			res := *g
			return &res
		}
	}

	// 4. Base title fallback (without Remake / Remastered / Definitive modifiers)
	if baseKey := title.CanonicalKey(title.SanitizeBaseTitle(trimmed)); baseKey != "" {
		if g, ok := m.baseCanonicalMap[baseKey]; ok {
			res := *g
			return &res
		}
	}

	// 5. Bounded fuzzy fallback on candidates sharing the first normalized token
	if cKey != "" {
		qFields := strings.Fields(cKey)
		if len(qFields) > 0 {
			if cands := m.firstTokenMap[qFields[0]]; len(cands) > 0 {
				var best *GameEntity
				bestScore := 0.0
				qNorm := title.ConvertRomanNumerals(cKey, true)
				for _, cand := range cands {
					candKey := title.CanonicalKey(cand.CleanTitle)
					if candKey == "" {
						candKey = cand.CanonicalKey
					}
					cNorm := title.ConvertRomanNumerals(candKey, true)
					maxRunes := len([]rune(qNorm))
					if cl := len([]rune(cNorm)); cl > maxRunes {
						maxRunes = cl
					}
					if maxRunes == 0 {
						continue
					}
					sim := 1.0 - float64(title.LevenshteinRunes(qNorm, cNorm))/float64(maxRunes)
					if sim >= 0.84 && (best == nil || sim > bestScore) {
						cp := *cand
						best = &cp
						bestScore = sim
					}
				}
				if best != nil {
					return best
				}
			}
		}
	}

	return nil
}
