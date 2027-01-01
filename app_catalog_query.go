package main

import (
	"math"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"
	"unicode"

	"gamevault/pkg/database"

	"golang.org/x/text/unicode/norm"
)

const (
	srcMaskFTP     uint8 = 1 << 0
	srcMaskTorrent uint8 = 1 << 1
	srcMaskDDL     uint8 = 1 << 2
)

var (
	yearRegex       = regexp.MustCompile(`\b(19\d\d|20\d\d)\b`)
	collectionRegex = regexp.MustCompile(`(?i)series|collection|anthology|trilogy|антология|трилогия|сборник`)
)

// CatalogQueryRequest defines server-side filtering, search, sorting, and pagination parameters.
type CatalogQueryRequest struct {
	Scope           string   `json:"scope"`           // "torrent" | "ftp" | "all"
	Query           string   `json:"query"`
	Source          string   `json:"source"`          // "all" | "ddl" | "torrent" | "ftp"
	Genre           string   `json:"genre"`           // "all" or genre name
	Tags            []string `json:"tags"`            // multi-select AND
	Rating          string   `json:"rating"`          // "all" | "95" | "80" | "70" | "mixed" | "negative"
	Size            string   `json:"size"`            // "all" | "under5gb" | "5to20gb" | "20to50gb" | "over50gb"
	Year            string   `json:"year"`            // "all" | "2024_plus" | "2020_2023" | "2015_2019" | "before_2015"
	ControllerOnly  bool     `json:"controllerOnly"`
	CollectionsOnly bool     `json:"collectionsOnly"`
	Sort            string   `json:"sort"`            // "added_desc" | "updated_desc" | "date_desc" | "name" | "size_desc" | "size_asc" | "rating_desc" | "popular_desc"
	Offset          int      `json:"offset"`
	Limit           int      `json:"limit"`
}

// CatalogPageResponse returns a paginated slice of games plus total match count.
type CatalogPageResponse struct {
	Items   []database.GameEntity `json:"items"`
	Total   int                   `json:"total"`
	Offset  int                   `json:"offset"`
	Limit   int                   `json:"limit"`
	HasMore bool                  `json:"hasMore"`
}

// CatalogFacetItem represents a single genre or tag facet with its item count.
type CatalogFacetItem struct {
	Name  string `json:"name"`
	Count int    `json:"count"`
}

// CatalogFacetsResponse returns precomputed total and genre/tag facets for a catalog scope.
type CatalogFacetsResponse struct {
	Total  int                `json:"total"`
	Genres []CatalogFacetItem `json:"genres"`
	Tags   []CatalogFacetItem `json:"tags"`
}

type indexedCatalogEntry struct {
	gameIdx           int
	sourceMask        uint8
	genresLower       []string
	tagsLower         []string
	releaseYear       int
	releaseTimeMs     int64
	addedTimeMs       int64
	updatedTimeMs     int64
	hasController     bool
	isCollection      bool
	displayTitleLower string
	steamTitleLower   string
	titleNorm         string
	collapsedTitle    string
	titleTokens       []string
	metaCorpus        string
	metaTokens        []string
}

type catalogScopeIndex struct {
	version uint64
	games   []database.GameEntity
	entries []indexedCatalogEntry
	byID    map[int64]int
	genres  []CatalogFacetItem
	tags    []CatalogFacetItem
}

var romanToArabic = map[string]string{
	"i": "1", "ii": "2", "iii": "3", "iv": "4", "v": "5",
	"vi": "6", "vii": "7", "viii": "8", "ix": "9", "x": "10",
	"xi": "11", "xii": "12", "xiii": "13", "xiv": "14", "xv": "15",
}

var searchAcronyms = map[string]string{
	"gta":  "grand theft auto",
	"cod":  "call of duty",
	"tes":  "the elder scrolls",
	"nfs":  "need for speed",
	"ac":   "assassins creed",
	"rdr":  "red dead redemption",
	"sw":   "star wars",
	"lotr": "lord of the rings",
	"mk":   "mortal kombat",
	"re":   "resident evil",
	"tf2":  "team fortress 2",
	"bf":   "battlefield",
	"ds":   "dark souls",
	"me":   "mass effect",
	"гта":  "grand theft auto",
	"тес":  "the elder scrolls",
	"рдр":  "red dead redemption",
	"крд":  "call of duty",
	"кс":   "counter strike",
}

var searchRuAliases = map[string]string{
	"ведьмак":   "witcher",
	"киберпанк": "cyberpunk",
	"скайрим":   "skyrim",
	"обливион":  "oblivion",
	"фоллаут":   "fallout",
	"сталкер":   "stalker",
	"сибирь":    "syberia",
	"метро":     "metro",
	"мафия":     "mafia",
	"дум":       "doom",
	"портал":    "portal",
	"биошок":    "bioshock",
	"хогвартс":  "hogwarts",
	"варкрафт":  "warcraft",
	"старкрафт": "starcraft",
	"диабло":    "diablo",
	"обитель":   "resident evil",
	"призрак":   "ghost",
}

var enToRuLayout = map[rune]rune{
	'q': 'й', 'w': 'ц', 'e': 'у', 'r': 'к', 't': 'е', 'y': 'н', 'u': 'г', 'i': 'ш', 'o': 'щ', 'p': 'з', '[': 'х', ']': 'ъ',
	'a': 'ф', 's': 'ы', 'd': 'в', 'f': 'а', 'g': 'п', 'h': 'р', 'j': 'о', 'k': 'л', 'l': 'д', ';': 'ж', '\'': 'э',
	'z': 'я', 'x': 'ч', 'c': 'с', 'v': 'м', 'b': 'и', 'n': 'т', 'm': 'ь', ',': 'б', '.': 'ю',
}

var ruToEnLayout = func() map[rune]rune {
	m := make(map[rune]rune, len(enToRuLayout))
	for en, ru := range enToRuLayout {
		m[ru] = en
	}
	return m
}()

var cyrTranslit = map[rune]string{
	'а': "a", 'б': "b", 'в': "v", 'г': "g", 'д': "d", 'е': "e", 'ё': "e", 'ж': "zh", 'з': "z",
	'и': "i", 'й': "y", 'к': "k", 'л': "l", 'м': "m", 'н': "n", 'о': "o", 'п': "p", 'р': "r",
	'с': "s", 'т': "t", 'у': "u", 'ф': "f", 'х': "kh", 'ц': "ts", 'ч': "ch", 'ш': "sh", 'щ': "shch",
	'ъ': "", 'ы': "y", 'ь': "", 'э': "e", 'ю': "yu", 'я': "ya",
}

func isCyrillic(s string) bool {
	for _, r := range s {
		if (r >= 'а' && r <= 'я') || (r >= 'А' && r <= 'Я') || r == 'ё' || r == 'Ё' {
			return true
		}
	}
	return false
}

func normalizeSearchTextGo(input string) string {
	if input == "" {
		return ""
	}
	folded := strings.ToLower(input)
	folded = norm.NFD.String(folded)

	var sb strings.Builder
	sb.Grow(len(folded))
	for _, r := range folded {
		if unicode.Is(unicode.Mn, r) {
			continue
		}
		if r == '&' {
			sb.WriteString(" and ")
			continue
		}
		if r == '\'' || r == '’' {
			sb.WriteRune('\'')
			continue
		}
		if unicode.IsLetter(r) || unicode.IsNumber(r) {
			sb.WriteRune(r)
		} else {
			sb.WriteRune(' ')
		}
	}

	rawWords := strings.Fields(sb.String())
	if len(rawWords) == 0 {
		return ""
	}
	words := make([]string, 0, len(rawWords))
	for _, w := range rawWords {
		w = strings.TrimSuffix(w, "'s")
		w = strings.ReplaceAll(w, "'", "")
		if w == "" {
			continue
		}
		if mapped, ok := romanToArabic[w]; ok {
			w = mapped
		}
		words = append(words, w)
	}
	return strings.Join(words, " ")
}

func swapKeyboardLayoutGo(s string) string {
	m := enToRuLayout
	if isCyrillic(s) {
		m = ruToEnLayout
	}
	var sb strings.Builder
	sb.Grow(len(s) * 2)
	for _, r := range strings.ToLower(s) {
		if mapped, ok := m[r]; ok {
			sb.WriteRune(mapped)
		} else {
			sb.WriteRune(r)
		}
	}
	return sb.String()
}

func transliterateCyrToLatGo(s string) string {
	var sb strings.Builder
	sb.Grow(len(s))
	for _, r := range strings.ToLower(s) {
		if mapped, ok := cyrTranslit[r]; ok {
			sb.WriteString(mapped)
		} else {
			sb.WriteRune(r)
		}
	}
	return sb.String()
}

func damerauLevenshteinAtMost1Runes(a, b []rune) bool {
	la, lb := len(a), len(b)
	if la == lb {
		diff := 0
		firstDiff := -1
		for i := 0; i < la; i++ {
			if a[i] != b[i] {
				diff++
				if firstDiff == -1 {
					firstDiff = i
				} else if diff == 2 && i == firstDiff+1 && a[firstDiff] == b[i] && a[i] == b[firstDiff] {
					continue
				} else {
					return false
				}
			}
		}
		if diff <= 1 {
			return true
		}
		return diff == 2 && firstDiff >= 0 && firstDiff+1 < la && a[firstDiff] == b[firstDiff+1]
	}
	if la-lb > 1 || lb-la > 1 {
		return false
	}
	shorter, longer := a, b
	if la > lb {
		shorter, longer = b, a
	}
	i, j := 0, 0
	skipped := false
	for i < len(shorter) && j < len(longer) {
		if shorter[i] == longer[j] {
			i++
			j++
		} else {
			if skipped {
				return false
			}
			skipped = true
			j++
		}
	}
	return true
}

func damerauLevenshteinAtMost1Go(a, b string) bool {
	if a == b {
		return true
	}
	return damerauLevenshteinAtMost1Runes([]rune(a), []rune(b))
}

type searchTokenVariantsGo struct {
	raw      string
	rawRunes []rune
	variants []string
}

type preparedSearchQueryGo struct {
	rawLower        string
	normQuery       string
	collapsedQuery  string
	tokens          []searchTokenVariantsGo
	expandedPhrases []string
	ftsEligible     bool
}

func prepareSearchQueryGo(rawQuery string) *preparedSearchQueryGo {
	trimmed := strings.TrimSpace(rawQuery)
	if trimmed == "" {
		return nil
	}
	rawLower := strings.ToLower(trimmed)
	normQuery := normalizeSearchTextGo(trimmed)
	collapsedQuery := strings.ReplaceAll(normQuery, " ", "")

	rawTokens := strings.Fields(normQuery)
	tokens := make([]searchTokenVariantsGo, 0, len(rawTokens))
	hasAliasOrExpansion := false

	for _, tok := range rawTokens {
		seen := map[string]struct{}{tok: {}}
		vars := []string{tok}
		addVar := func(v string) {
			if v == "" {
				return
			}
			if _, exists := seen[v]; !exists {
				seen[v] = struct{}{}
				vars = append(vars, v)
			}
		}

		if swapped := normalizeSearchTextGo(swapKeyboardLayoutGo(tok)); swapped != "" && swapped != tok {
			addVar(swapped)
		}
		if isCyrillic(tok) {
			if alias, ok := searchRuAliases[tok]; ok {
				addVar(alias)
				hasAliasOrExpansion = true
			}
			if tr := transliterateCyrToLatGo(tok); tr != "" && tr != tok {
				addVar(tr)
				hasAliasOrExpansion = true
			}
		}
		if acr, ok := searchAcronyms[tok]; ok {
			addVar(acr)
			hasAliasOrExpansion = true
		}
		tokens = append(tokens, searchTokenVariantsGo{
			raw:      tok,
			rawRunes: []rune(tok),
			variants: vars,
		})
	}

	var expandedPhrases []string
	if swappedWhole := normalizeSearchTextGo(swapKeyboardLayoutGo(trimmed)); swappedWhole != "" && swappedWhole != normQuery {
		expandedPhrases = append(expandedPhrases, swappedWhole)
	}
	if acr, ok := searchAcronyms[normQuery]; ok {
		expandedPhrases = append(expandedPhrases, acr)
		hasAliasOrExpansion = true
	}
	if alias, ok := searchRuAliases[normQuery]; ok {
		expandedPhrases = append(expandedPhrases, alias)
		hasAliasOrExpansion = true
	}
	if isCyrillic(normQuery) {
		if trWhole := normalizeSearchTextGo(transliterateCyrToLatGo(normQuery)); trWhole != "" && trWhole != normQuery {
			expandedPhrases = append(expandedPhrases, trWhole)
			hasAliasOrExpansion = true
		}
	}

	return &preparedSearchQueryGo{
		rawLower:        rawLower,
		normQuery:       normQuery,
		collapsedQuery:  collapsedQuery,
		tokens:          tokens,
		expandedPhrases: expandedPhrases,
		ftsEligible:     len(tokens) > 0 && !hasAliasOrExpansion && len([]rune(rawTokens[0])) >= 2,
	}
}

func scoreGameSearchGo(e *indexedCatalogEntry, pq *preparedSearchQueryGo) int {
	if e.displayTitleLower == pq.rawLower || e.steamTitleLower == pq.rawLower {
		return 1000
	}
	if pq.normQuery != "" && e.titleNorm == pq.normQuery {
		return 950
	}
	if strings.HasPrefix(e.displayTitleLower, pq.rawLower) || (e.steamTitleLower != "" && strings.HasPrefix(e.steamTitleLower, pq.rawLower)) {
		return 820
	}
	if pq.normQuery != "" && strings.HasPrefix(e.titleNorm, pq.normQuery) {
		return 780
	}
	if len(pq.collapsedQuery) >= 3 && strings.Contains(e.collapsedTitle, pq.collapsedQuery) {
		return 720
	}
	if pq.normQuery != "" && strings.Contains(e.titleNorm, pq.normQuery) {
		return 650
	}
	for _, phrase := range pq.expandedPhrases {
		if strings.Contains(e.titleNorm, phrase) {
			return 520
		}
	}
	if len(pq.tokens) == 0 {
		return 0
	}

	allInTitle := true
	usedFuzzy := false
	usedAlias := false

	for _, t := range pq.tokens {
		matchedTitle := false
		for _, v := range t.variants {
			if strings.ContainsRune(v, ' ') {
				if strings.Contains(e.titleNorm, v) {
					matchedTitle = true
					usedAlias = true
					break
				}
			} else {
				for _, tt := range e.titleTokens {
					if strings.HasPrefix(tt, v) || strings.Contains(tt, v) {
						matchedTitle = true
						if v != t.raw {
							usedAlias = true
						}
						break
					}
				}
				if matchedTitle {
					break
				}
			}
		}

		if !matchedTitle && len(t.rawRunes) >= 5 {
			for _, tt := range e.titleTokens {
				ttr := []rune(tt)
				diff := len(ttr) - len(t.rawRunes)
				if diff >= -1 && diff <= 1 && damerauLevenshteinAtMost1Runes(ttr, t.rawRunes) {
					matchedTitle = true
					usedFuzzy = true
					break
				}
			}
		}

		if !matchedTitle {
			allInTitle = false
			break
		}
	}

	if allInTitle {
		if usedFuzzy {
			return 260
		}
		if usedAlias {
			return 380
		}
		return 480
	}

	for _, t := range pq.tokens {
		matchedAny := false
		for _, v := range t.variants {
			if strings.Contains(e.titleNorm, v) || strings.Contains(e.metaCorpus, v) {
				matchedAny = true
				break
			}
		}
		if !matchedAny && len(t.rawRunes) >= 5 {
			for _, wt := range e.titleTokens {
				if damerauLevenshteinAtMost1Runes([]rune(wt), t.rawRunes) {
					matchedAny = true
					break
				}
			}
			if !matchedAny {
				for _, mt := range e.metaTokens {
					if damerauLevenshteinAtMost1Runes([]rune(mt), t.rawRunes) {
						matchedAny = true
						break
					}
				}
			}
		}
		if !matchedAny {
			return 0
		}
	}

	return 160
}

func parseDateToMsGo(raw string) int64 {
	s := strings.TrimSpace(raw)
	if s == "" {
		return 0
	}
	if n, err := strconv.ParseInt(s, 10, 64); err == nil && n > 0 {
		if n < 1e11 {
			return n * 1000
		}
		return n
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
		"2 Jan, 2006",
		"Jan 2, 2006",
		"2 Jan 2006",
		"Jan 2006",
	}
	for _, l := range layouts {
		if t, err := time.Parse(l, s); err == nil {
			return t.UnixMilli()
		}
	}
	return 0
}

func gameDisplayTitleGo(g *database.GameEntity) string {
	if t := strings.TrimSpace(g.CleanTitle); t != "" {
		return t
	}
	if t := strings.TrimSpace(g.SteamTitle); t != "" {
		return t
	}
	return strings.TrimSpace(g.RawName)
}

func sourceMaskForItem(sourceType, magnetURI string, uris []string, hosters []string) uint8 {
	hasTorrent := sourceType == "torrent" || magnetURI != ""
	if !hasTorrent {
		for _, u := range uris {
			if strings.HasPrefix(strings.ToLower(strings.TrimSpace(u)), "magnet:") {
				hasTorrent = true
				break
			}
		}
	}
	hasDDL := sourceType == "ddl" || len(hosters) > 0
	if !hasDDL {
		for _, u := range uris {
			lu := strings.ToLower(strings.TrimSpace(u))
			if strings.HasPrefix(lu, "http://") || strings.HasPrefix(lu, "https://") {
				hasDDL = true
				break
			}
		}
	}
	var mask uint8
	if hasTorrent {
		mask |= srcMaskTorrent
	}
	if hasDDL {
		mask |= srcMaskDDL
	}
	if !hasTorrent && !hasDDL {
		mask |= srcMaskFTP
	}
	return mask
}

func uniqueTokens(normStr string) []string {
	fields := strings.Fields(normStr)
	if len(fields) == 0 {
		return nil
	}
	seen := make(map[string]struct{}, len(fields))
	out := make([]string, 0, len(fields))
	for _, f := range fields {
		if _, ok := seen[f]; !ok {
			seen[f] = struct{}{}
			out = append(out, f)
		}
	}
	return out
}

func buildIndexedCatalogEntry(gameIdx int, g *database.GameEntity) indexedCatalogEntry {
	mask := sourceMaskForItem(g.SourceType, g.MagnetURI, g.URIs, g.Hosters)
	for _, v := range g.Variants {
		mask |= sourceMaskForItem(v.SourceType, v.MagnetURI, v.URIs, v.Hosters)
	}

	var genresLower []string
	if len(g.Genres) > 0 {
		genresLower = make([]string, 0, len(g.Genres))
		for _, raw := range g.Genres {
			trimmed := strings.TrimSpace(raw)
			if trimmed == "" {
				continue
			}
			genresLower = append(genresLower, strings.ToLower(trimmed))
		}
	}

	var tagsLower []string
	if len(g.Tags) > 0 {
		tagsLower = make([]string, 0, len(g.Tags))
		for _, raw := range g.Tags {
			trimmed := strings.TrimSpace(raw)
			if trimmed == "" {
				continue
			}
			tagsLower = append(tagsLower, strings.ToLower(trimmed))
		}
	}

	releaseYear := 0
	if g.ReleaseDate != "" {
		if m := yearRegex.FindString(g.ReleaseDate); m != "" {
			releaseYear, _ = strconv.Atoi(m)
		}
	}

	addedMs := parseDateToMsGo(g.UploadDate)
	if addedMs == 0 {
		addedMs = parseDateToMsGo(g.CreatedAt)
	}
	if addedMs == 0 {
		addedMs = parseDateToMsGo(g.UpdatedAt)
	}
	updatedMs := parseDateToMsGo(g.UploadDate)
	if updatedMs == 0 {
		updatedMs = parseDateToMsGo(g.UpdatedAt)
	}
	if updatedMs == 0 {
		updatedMs = parseDateToMsGo(g.CreatedAt)
	}

	displayTitle := gameDisplayTitleGo(g)
	cleanLower := strings.ToLower(g.CleanTitle)
	if cleanLower == "" {
		cleanLower = strings.ToLower(g.RawName)
	}
	steamLower := strings.ToLower(g.SteamTitle)
	titleNorm := normalizeSearchTextGo(cleanLower + " " + steamLower)

	var metaBuilder strings.Builder
	for _, s := range g.Genres {
		metaBuilder.WriteString(s)
		metaBuilder.WriteRune(' ')
	}
	for _, s := range g.Tags {
		metaBuilder.WriteString(s)
		metaBuilder.WriteRune(' ')
	}
	for _, s := range g.Publishers {
		metaBuilder.WriteString(s)
		metaBuilder.WriteRune(' ')
	}
	for _, v := range g.Variants {
		metaBuilder.WriteString(v.RawName)
		metaBuilder.WriteRune(' ')
		metaBuilder.WriteString(v.TorrentSource)
		metaBuilder.WriteRune(' ')
	}
	metaCorpus := normalizeSearchTextGo(metaBuilder.String())

	return indexedCatalogEntry{
		gameIdx:           gameIdx,
		sourceMask:        mask,
		genresLower:       genresLower,
		tagsLower:         tagsLower,
		releaseYear:       releaseYear,
		releaseTimeMs:     parseDateToMsGo(g.ReleaseDate),
		addedTimeMs:       addedMs,
		updatedTimeMs:     updatedMs,
		hasController:     g.ControllerSupport == "full" || g.ControllerSupport == "partial",
		isCollection:      g.IsCollection || (g.SourceType == "ftp" && collectionRegex.MatchString(g.ParentPath)),
		displayTitleLower: strings.ToLower(displayTitle),
		steamTitleLower:   steamLower,
		titleNorm:         titleNorm,
		collapsedTitle:    strings.ReplaceAll(titleNorm, " ", ""),
		titleTokens:       uniqueTokens(titleNorm),
		metaCorpus:        metaCorpus,
		metaTokens:        uniqueTokens(metaCorpus),
	}
}

func computeCatalogFacets(games []database.GameEntity) ([]CatalogFacetItem, []CatalogFacetItem) {
	genreCounts := make(map[string]int, 32)
	tagCounts := make(map[string]int, 128)
	for i := range games {
		g := &games[i]
		for _, raw := range g.Genres {
			if trimmed := strings.TrimSpace(raw); trimmed != "" {
				genreCounts[trimmed]++
			}
		}
		for _, raw := range g.Tags {
			if trimmed := strings.TrimSpace(raw); trimmed != "" {
				tagCounts[trimmed]++
			}
		}
	}
	toFacets := func(m map[string]int) []CatalogFacetItem {
		out := make([]CatalogFacetItem, 0, len(m))
		for name, count := range m {
			out = append(out, CatalogFacetItem{Name: name, Count: count})
		}
		sort.Slice(out, func(i, j int) bool {
			if out[i].Count != out[j].Count {
				return out[i].Count > out[j].Count
			}
			return out[i].Name < out[j].Name
		})
		return out
	}
	return toFacets(genreCounts), toFacets(tagCounts)
}

func buildCatalogScopeIndex(version uint64, games []database.GameEntity) *catalogScopeIndex {
	entries := make([]indexedCatalogEntry, len(games))
	byID := make(map[int64]int, len(games)*2)

	for i := range games {
		g := &games[i]
		if g.ID > 0 {
			byID[g.ID] = i
		}
		for _, v := range g.Variants {
			if v.ID > 0 {
				if _, exists := byID[v.ID]; !exists {
					byID[v.ID] = i
				}
			}
		}
		entries[i] = buildIndexedCatalogEntry(i, g)
	}

	genres, tags := computeCatalogFacets(games)

	return &catalogScopeIndex{
		version: version,
		games:   games,
		entries: entries,
		byID:    byID,
		genres:  genres,
		tags:    tags,
	}
}

func equalStringSlices(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

func (a *App) patchQueryIndexesEnriched(enriched *database.GameEntity) {
	if enriched == nil {
		return
	}
	a.queryIndexMu.Lock()
	defer a.queryIndexMu.Unlock()
	if len(a.queryIndexes) == 0 {
		return
	}
	for scope, idx := range a.queryIndexes {
		if idx == nil || len(idx.games) == 0 {
			continue
		}
		var targets []int
		seen := make(map[int]struct{})
		if enriched.ID > 0 {
			if pos, ok := idx.byID[enriched.ID]; ok {
				if _, dup := seen[pos]; !dup {
					seen[pos] = struct{}{}
					targets = append(targets, pos)
				}
			}
		}
		if enriched.SteamAppID > 0 {
			for i := range idx.games {
				if idx.games[i].SteamAppID == enriched.SteamAppID {
					if _, dup := seen[i]; !dup {
						seen[i] = struct{}{}
						targets = append(targets, i)
					}
				}
			}
		}
		if len(targets) == 0 {
			continue
		}
		nextGames := make([]database.GameEntity, len(idx.games))
		copy(nextGames, idx.games)
		nextEntries := make([]indexedCatalogEntry, len(idx.entries))
		copy(nextEntries, idx.entries)
		facetsChanged := false
		for _, pos := range targets {
			prevGenres := nextGames[pos].Genres
			prevTags := nextGames[pos].Tags
			applyEnrichedFields(&nextGames[pos], enriched)
			if !facetsChanged && (!equalStringSlices(prevGenres, nextGames[pos].Genres) || !equalStringSlices(prevTags, nextGames[pos].Tags)) {
				facetsChanged = true
			}
			nextEntries[pos] = buildIndexedCatalogEntry(pos, &nextGames[pos])
		}
		genres, tags := idx.genres, idx.tags
		if facetsChanged {
			genres, tags = computeCatalogFacets(nextGames)
		}
		a.queryIndexes[scope] = &catalogScopeIndex{
			version: idx.version,
			games:   nextGames,
			entries: nextEntries,
			byID:    idx.byID,
			genres:  genres,
			tags:    tags,
		}
	}
}

func (a *App) patchQueryIndexesFavorite(gameID int64, status string) {
	if gameID <= 0 {
		return
	}
	a.queryIndexMu.Lock()
	defer a.queryIndexMu.Unlock()
	if len(a.queryIndexes) == 0 {
		return
	}
	for scope, idx := range a.queryIndexes {
		if idx == nil || len(idx.games) == 0 {
			continue
		}
		pos, ok := idx.byID[gameID]
		if !ok || pos < 0 || pos >= len(idx.games) {
			continue
		}
		nextGames := make([]database.GameEntity, len(idx.games))
		copy(nextGames, idx.games)
		nextGames[pos].FavoriteStatus = status
		a.queryIndexes[scope] = &catalogScopeIndex{
			version: idx.version,
			games:   nextGames,
			entries: idx.entries,
			byID:    idx.byID,
			genres:  idx.genres,
			tags:    idx.tags,
		}
	}
}

func (a *App) patchQueryIndexesReview(appID int, desc string, pct, tot int) {
	if appID <= 0 {
		return
	}
	a.queryIndexMu.Lock()
	defer a.queryIndexMu.Unlock()
	if len(a.queryIndexes) == 0 {
		return
	}
	for scope, idx := range a.queryIndexes {
		if idx == nil || len(idx.games) == 0 {
			continue
		}
		var targets []int
		for i := range idx.games {
			if idx.games[i].SteamAppID == appID {
				targets = append(targets, i)
			}
		}
		if len(targets) == 0 {
			continue
		}
		nextGames := make([]database.GameEntity, len(idx.games))
		copy(nextGames, idx.games)
		for _, pos := range targets {
			nextGames[pos].ReviewScoreDesc = desc
			nextGames[pos].ReviewPercent = pct
			nextGames[pos].TotalReviews = tot
		}
		a.queryIndexes[scope] = &catalogScopeIndex{
			version: idx.version,
			games:   nextGames,
			entries: idx.entries,
			byID:    idx.byID,
			genres:  idx.genres,
			tags:    idx.tags,
		}
	}
}

func normalizeCatalogScope(scope string) string {
	switch strings.ToLower(strings.TrimSpace(scope)) {
	case "ftp":
		return "ftp"
	case "torrent":
		return "torrent"
	default:
		return "all"
	}
}

func (a *App) getCatalogScopeIndex(scope string) (*catalogScopeIndex, error) {
	scope = normalizeCatalogScope(scope)
	ver := a.queryIndexVersion.Load()

	a.queryIndexMu.RLock()
	if a.queryIndexes != nil {
		if idx, ok := a.queryIndexes[scope]; ok && idx != nil && idx.version == ver {
			a.queryIndexMu.RUnlock()
			return idx, nil
		}
	}
	a.queryIndexMu.RUnlock()

	var games []database.GameEntity
	switch scope {
	case "torrent":
		a.torrentMu.RLock()
		ready := a.torrentCacheValid && a.torrentCache != nil
		a.torrentMu.RUnlock()
		if !ready {
			a.torrentMu.Lock()
			_, err := a.ensureTorrentCacheLocked(false)
			a.torrentMu.Unlock()
			if err != nil {
				return nil, err
			}
		}
		a.torrentMu.RLock()
		if len(a.torrentCache) > 0 {
			games = make([]database.GameEntity, len(a.torrentCache))
			copy(games, a.torrentCache)
		}
		a.torrentMu.RUnlock()
	case "ftp":
		a.catalogMu.Lock()
		if a.catalogCacheValid && a.catalogCache != nil {
			if len(a.catalogCache) > 0 {
				games = make([]database.GameEntity, len(a.catalogCache))
				copy(games, a.catalogCache)
			}
		} else if a.db != nil {
			if loaded, err := a.db.GetAllGames(); err == nil {
				a.catalogCache = loaded
				a.catalogCacheValid = true
				if len(loaded) > 0 {
					games = make([]database.GameEntity, len(loaded))
					copy(games, loaded)
				}
			}
		}
		a.catalogMu.Unlock()
	default: // "all"
		a.torrentMu.RLock()
		torReady := a.torrentCacheValid && a.torrentCache != nil
		a.torrentMu.RUnlock()
		if !torReady {
			a.torrentMu.Lock()
			_, _ = a.ensureTorrentCacheLocked(false)
			a.torrentMu.Unlock()
		}
		a.torrentMu.RLock()
		var torGames []database.GameEntity
		if len(a.torrentCache) > 0 {
			torGames = make([]database.GameEntity, len(a.torrentCache))
			copy(torGames, a.torrentCache)
		}
		a.torrentMu.RUnlock()

		var ftpGames []database.GameEntity
		a.catalogMu.Lock()
		if a.catalogCacheValid && a.catalogCache != nil {
			if len(a.catalogCache) > 0 {
				ftpGames = make([]database.GameEntity, len(a.catalogCache))
				copy(ftpGames, a.catalogCache)
			}
		} else if a.db != nil {
			if loaded, err := a.db.GetAllGames(); err == nil {
				a.catalogCache = loaded
				a.catalogCacheValid = true
				if len(loaded) > 0 {
					ftpGames = make([]database.GameEntity, len(loaded))
					copy(ftpGames, loaded)
				}
			}
		}
		a.catalogMu.Unlock()

		if len(ftpGames) == 0 {
			games = torGames
		} else if len(torGames) == 0 {
			games = ftpGames
		} else {
			combined := make([]database.GameEntity, 0, len(ftpGames)+len(torGames))
			combined = append(combined, ftpGames...)
			combined = append(combined, torGames...)
			games = database.DeduplicateGames(combined)
		}
	}

	// Re-read version after potentially warming caches so future invalidations are never masked.
	ver = a.queryIndexVersion.Load()
	built := buildCatalogScopeIndex(ver, games)

	a.queryIndexMu.Lock()
	if a.queryIndexes == nil {
		a.queryIndexes = make(map[string]*catalogScopeIndex, 3)
	}
	a.queryIndexes[scope] = built
	a.queryIndexMu.Unlock()

	return built, nil
}

func containsLowerStr(list []string, target string) bool {
	for _, s := range list {
		if s == target {
			return true
		}
	}
	return false
}

func matchesEntryFilters(e *indexedCatalogEntry, g *database.GameEntity, req *CatalogQueryRequest, selSource uint8, selGenre string, selTags []string) bool {
	if selSource != 0 && (e.sourceMask&selSource) == 0 {
		return false
	}
	if selGenre != "" && !containsLowerStr(e.genresLower, selGenre) {
		return false
	}
	if len(selTags) > 0 {
		for _, t := range selTags {
			if !containsLowerStr(e.tagsLower, t) {
				return false
			}
		}
	}

	switch req.Rating {
	case "95":
		if g.ReviewPercent < 95 || g.TotalReviews < 10 {
			return false
		}
	case "80":
		if g.ReviewPercent < 80 || g.TotalReviews < 5 {
			return false
		}
	case "70":
		if g.ReviewPercent < 70 {
			return false
		}
	case "mixed":
		if g.ReviewPercent < 40 || g.ReviewPercent >= 70 {
			return false
		}
	case "negative":
		if g.ReviewPercent >= 40 || g.TotalReviews == 0 {
			return false
		}
	}

	const (
		gb5  int64 = 5 * 1024 * 1024 * 1024
		gb20 int64 = 20 * 1024 * 1024 * 1024
		gb50 int64 = 50 * 1024 * 1024 * 1024
	)
	switch req.Size {
	case "under5gb":
		if g.SizeBytes <= 0 || g.SizeBytes >= gb5 {
			return false
		}
	case "5to20gb":
		if g.SizeBytes < gb5 || g.SizeBytes >= gb20 {
			return false
		}
	case "20to50gb":
		if g.SizeBytes < gb20 || g.SizeBytes >= gb50 {
			return false
		}
	case "over50gb":
		if g.SizeBytes < gb50 {
			return false
		}
	}

	switch req.Year {
	case "2024_plus":
		if e.releaseYear < 2024 {
			return false
		}
	case "2020_2023":
		if e.releaseYear < 2020 || e.releaseYear > 2023 {
			return false
		}
	case "2015_2019":
		if e.releaseYear < 2015 || e.releaseYear > 2019 {
			return false
		}
	case "before_2015":
		if e.releaseYear == 0 || e.releaseYear >= 2015 {
			return false
		}
	}

	if req.ControllerOnly && !e.hasController {
		return false
	}
	if req.CollectionsOnly && !e.isCollection {
		return false
	}
	return true
}

func compareIndexedEntries(idx *catalogScopeIndex, i, j int, sortKey string) bool {
	ea := &idx.entries[i]
	eb := &idx.entries[j]
	ga := &idx.games[ea.gameIdx]
	gb := &idx.games[eb.gameIdx]

	switch sortKey {
	case "added_desc", "":
		if ea.addedTimeMs != eb.addedTimeMs {
			return ea.addedTimeMs > eb.addedTimeMs
		}
		return ga.ID > gb.ID
	case "updated_desc":
		if ea.updatedTimeMs != eb.updatedTimeMs {
			return ea.updatedTimeMs > eb.updatedTimeMs
		}
		return ga.ID > gb.ID
	case "size_desc":
		if ga.SizeBytes != gb.SizeBytes {
			return ga.SizeBytes > gb.SizeBytes
		}
		return ga.ID > gb.ID
	case "size_asc":
		sa, sb := ga.SizeBytes, gb.SizeBytes
		if sa <= 0 && sb <= 0 {
			return ga.ID > gb.ID
		}
		if sa <= 0 {
			return false
		}
		if sb <= 0 {
			return true
		}
		if sa != sb {
			return sa < sb
		}
		return ga.ID > gb.ID
	case "name":
		if ea.displayTitleLower != eb.displayTitleLower {
			return ea.displayTitleLower < eb.displayTitleLower
		}
		return ga.ID > gb.ID
	case "rating_desc":
		if ga.ReviewPercent != gb.ReviewPercent {
			return ga.ReviewPercent > gb.ReviewPercent
		}
		if ga.TotalReviews != gb.TotalReviews {
			return ga.TotalReviews > gb.TotalReviews
		}
		return ga.ID > gb.ID
	case "popular_desc":
		scoreA := math.Log10(float64(ga.TotalReviews+1)) * (float64(ga.ReviewPercent) / 100.0)
		scoreB := math.Log10(float64(gb.TotalReviews+1)) * (float64(gb.ReviewPercent) / 100.0)
		if scoreA != scoreB {
			return scoreA > scoreB
		}
		return ga.ID > gb.ID
	default: // "date_desc"
		at, bt := ea.releaseTimeMs, eb.releaseTimeMs
		if at > 0 && bt > 0 && at != bt {
			return at > bt
		}
		if at > 0 && bt == 0 {
			return true
		}
		if bt > 0 && at == 0 {
			return false
		}
		return ga.ID > gb.ID
	}
}

// QueryCatalogPage performs server-side filtering, FTS5/smart search, sorting, and pagination.
func (a *App) QueryCatalogPage(req CatalogQueryRequest) (CatalogPageResponse, error) {
	limit := req.Limit
	if limit <= 0 {
		limit = 200
	} else if limit > 500 {
		limit = 500
	}
	offset := req.Offset
	if offset < 0 {
		offset = 0
	}

	idx, err := a.getCatalogScopeIndex(req.Scope)
	if err != nil {
		return CatalogPageResponse{Items: []database.GameEntity{}, Offset: offset, Limit: limit}, err
	}

	var selSource uint8
	switch strings.ToLower(strings.TrimSpace(req.Source)) {
	case "ftp":
		selSource = srcMaskFTP
	case "torrent":
		selSource = srcMaskTorrent
	case "ddl":
		selSource = srcMaskDDL
	}

	selGenre := strings.ToLower(strings.TrimSpace(req.Genre))
	if selGenre == "all" {
		selGenre = ""
	}

	var selTags []string
	for _, t := range req.Tags {
		lt := strings.ToLower(strings.TrimSpace(t))
		if lt != "" {
			selTags = append(selTags, lt)
		}
	}

	pq := prepareSearchQueryGo(req.Query)

	type scoredMatch struct {
		entryIdx int
		score    int
	}
	var matches []scoredMatch

	// FTS5 fast path for straightforward prefix queries; falls back to full compact Go index
	// when FTS yields fewer than needed matches (preserving typo/translit/tag/variant hits).
	if pq != nil && pq.ftsEligible && a.db != nil {
		if ftsIDs, ftsErr := a.db.SearchGameIDsFTS(req.Query, 2000); ftsErr == nil && len(ftsIDs) > 0 {
			seen := make(map[int]struct{}, len(ftsIDs))
			for _, id := range ftsIDs {
				entryIdx, ok := idx.byID[id]
				if !ok {
					continue
				}
				if _, dup := seen[entryIdx]; dup {
					continue
				}
				seen[entryIdx] = struct{}{}
				e := &idx.entries[entryIdx]
				g := &idx.games[e.gameIdx]
				if !matchesEntryFilters(e, g, &req, selSource, selGenre, selTags) {
					continue
				}
				sc := scoreGameSearchGo(e, pq)
				if sc > 0 {
					matches = append(matches, scoredMatch{entryIdx: entryIdx, score: sc})
				}
			}
		}
	}

	if pq == nil || len(matches) == 0 || (len(matches) < offset+limit && pq.ftsEligible) {
		matches = matches[:0]
		for i := range idx.entries {
			e := &idx.entries[i]
			g := &idx.games[e.gameIdx]
			if !matchesEntryFilters(e, g, &req, selSource, selGenre, selTags) {
				continue
			}
			sc := 0
			if pq != nil {
				sc = scoreGameSearchGo(e, pq)
				if sc <= 0 {
					continue
				}
			}
			matches = append(matches, scoredMatch{entryIdx: i, score: sc})
		}
	}

	sortKey := strings.TrimSpace(req.Sort)
	sort.Slice(matches, func(aIdx, bIdx int) bool {
		if pq != nil && matches[aIdx].score != matches[bIdx].score {
			return matches[aIdx].score > matches[bIdx].score
		}
		return compareIndexedEntries(idx, matches[aIdx].entryIdx, matches[bIdx].entryIdx, sortKey)
	})

	total := len(matches)
	if offset >= total {
		return CatalogPageResponse{
			Items:   []database.GameEntity{},
			Total:   total,
			Offset:  offset,
			Limit:   limit,
			HasMore: false,
		}, nil
	}

	end := offset + limit
	if end > total {
		end = total
	}
	items := make([]database.GameEntity, end-offset)
	for k := offset; k < end; k++ {
		items[k-offset] = idx.games[idx.entries[matches[k].entryIdx].gameIdx]
	}

	return CatalogPageResponse{
		Items:   items,
		Total:   total,
		Offset:  offset,
		Limit:   limit,
		HasMore: end < total,
	}, nil
}

// GetCatalogFacets returns precomputed genre and tag counts for the requested catalog scope.
func (a *App) GetCatalogFacets(scope string) (CatalogFacetsResponse, error) {
	idx, err := a.getCatalogScopeIndex(scope)
	if err != nil {
		return CatalogFacetsResponse{Genres: []CatalogFacetItem{}, Tags: []CatalogFacetItem{}}, err
	}
	genres := idx.genres
	if genres == nil {
		genres = []CatalogFacetItem{}
	}
	tags := idx.tags
	if tags == nil {
		tags = []CatalogFacetItem{}
	}
	return CatalogFacetsResponse{
		Total:  len(idx.entries),
		Genres: genres,
		Tags:   tags,
	}, nil
}

// SearchCatalogQuick returns up to limit (max 100) matching games across both FTP and torrent catalogs.
func (a *App) SearchCatalogQuick(query string, limit int) (CatalogPageResponse, error) {
	if limit <= 0 {
		limit = 60
	} else if limit > 100 {
		limit = 100
	}
	return a.QueryCatalogPage(CatalogQueryRequest{
		Scope: "all",
		Query: query,
		Sort:  "popular_desc",
		Limit: limit,
	})
}
