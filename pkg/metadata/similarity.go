package metadata

import (
	"html"
	"math"
	"regexp"
	"strconv"
	"strings"
	"unicode"

	"gamevault/pkg/title"
)

var (
	technicalNumberWords = map[string]bool{
		"2d": true, "3d": true, "4k": true, "64": true, "360": true,
		"1080p": true, "720p": true, "60fps": true, "vr": true,
	}

	addonSingleTokens = map[string]bool{
		"ost": true, "dlc": true, "dlcs": true, "soundtrack": true,
		"artbook": true, "wallpaper": true, "demo": true,
		"prologue": true, "playtest": true, "teaser": true, "trailer": true,
	}

	addonPhraseRegex = regexp.MustCompile(`(?i)\b(sound\s+track|expansion\s+pack|supporter\s+pack|bonus\s+content|season\s+pass|digital\s+artbook|original\s+score)\b`)
)

func isJunkWord(w string) bool {
	return title.IsCanonicalJunk(w)
}

func foldDiacritics(r rune) rune {
	return title.FoldDiacritics(r)
}

// NormalizeTitle cleans game titles for resilient search and comparison.
func NormalizeTitle(raw string) string {
	return title.NormalizeForComparison(raw)
}

func expandAcronyms(text string) string {
	return title.ExpandAcronyms(text)
}

// CleanCanonicalKey returns a deterministic lowercase canonical key for grouping identical games/releases.
func CleanCanonicalKey(rawTitle string) string {
	return title.CanonicalKey(rawTitle)
}

// ExtractBilingualParts separates titles containing both Cyrillic and Latin parts.
func ExtractBilingualParts(rawTitle string) (cyrillicPart string, latinPart string) {
	return title.ExtractBilingualParts(rawTitle)
}

func hasAnyCyrillicRune(s string) bool {
	for _, r := range s {
		if unicode.Is(unicode.Cyrillic, r) {
			return true
		}
	}
	return false
}

// GenerateSearchQueries generates ordered multi-stage query variants for Steam Store search.
func GenerateSearchQueries(rawTitle string) []string {
	rawTitle = html.UnescapeString(rawTitle)
	clean := NormalizeTitle(rawTitle)
	sanitized := title.SanitizeForSteamSearch(rawTitle)
	if clean == "" && sanitized == "" {
		return nil
	}

	queries := make([]string, 0, 12)
	seen := make(map[string]bool)

	addQuery := func(q string) {
		q = strings.TrimSpace(q)
		if q != "" && !seen[strings.ToLower(q)] {
			queries = append(queries, q)
			seen[strings.ToLower(q)] = true
		}
	}

	// 1. Bilingual split: prioritize Latin segment when mixed Cyrillic + Latin exists
	if cyr, lat := ExtractBilingualParts(rawTitle); cyr != "" && lat != "" {
		addQuery(title.SanitizeForSteamSearch(lat))
		addQuery(NormalizeTitle(lat))
		addQuery(NormalizeTitle(cyr))
	}

	// 2. Slash / pipe dual-title segments
	if strings.ContainsAny(rawTitle, "/\\|") {
		parts := strings.FieldsFunc(rawTitle, func(r rune) bool {
			return r == '/' || r == '\\' || r == '|'
		})
		for _, p := range parts {
			addQuery(NormalizeTitle(p))
		}
	}

	// 3. Exact display-sanitized title & canonical normalized title
	addQuery(sanitized)
	addQuery(clean)

	// 4. Acronym expansion (e.g. "gta vice city de" -> "grand theft auto vice city definitive edition")
	if expanded := expandAcronyms(clean); expanded != clean {
		addQuery(expanded)
	}

	// 5. Base title stripped of Remake / Remastered / Definitive for Steam listings like "SILENT HILL 2" or "Resident Evil 2"
	if base := title.SanitizeBaseTitle(rawTitle); base != "" {
		addQuery(base)
		addQuery(NormalizeTitle(base))
	}

	// 6. Subtitle split on ':' or ' - ' (try primary franchise title if at least 2 words)
	for _, sep := range []string{":", " - "} {
		if idx := strings.Index(sanitized, sep); idx > 0 {
			head := strings.TrimSpace(sanitized[:idx])
			if len(strings.Fields(head)) >= 2 {
				addQuery(head)
			}
		}
	}

	// 7. Roman <-> Arabic conversions
	if arabicVariant := convertRomanNumerals(clean, true); arabicVariant != clean {
		addQuery(arabicVariant)
	}
	if romanVariant := convertRomanNumerals(clean, false); romanVariant != clean {
		addQuery(romanVariant)
	}

	// 8. Transliteration / localized alias fallback for Cyrillic-only titles
	if hasAnyCyrillicRune(rawTitle) {
		if tr := title.TransliterateCyrillicToLatin(clean); tr != "" && tr != clean {
			addQuery(tr)
		}
	}

	// 9. Shortened core franchise prefix (first 3 words for very long titles)
	words := strings.Fields(clean)
	if len(words) > 3 {
		addQuery(strings.Join(words[:3], " "))
	}

	return queries
}

func convertRomanNumerals(text string, toArabic bool) string {
	return title.ConvertRomanNumerals(text, toArabic)
}

// wordsMatch checks if two normalized tokens match directly or via stems/numerals/typos.
func wordsMatch(w1, w2 string) bool {
	if w1 == w2 {
		return true
	}
	if exp, ok := title.AcronymExpansions[w1]; ok && exp == w2 {
		return true
	}
	if exp, ok := title.AcronymExpansions[w2]; ok && exp == w1 {
		return true
	}
	s1 := strings.TrimSuffix(w1, "s")
	s2 := strings.TrimSuffix(w2, "s")
	if s1 != "" && s1 == s2 {
		return true
	}
	e1 := strings.TrimSuffix(w1, "e")
	e2 := strings.TrimSuffix(w2, "e")
	if e1 != "" && e1 == e2 && len(e1) >= 3 {
		return true
	}
	if title.RomanToArabic[w1] == w2 || title.RomanToArabic[w2] == w1 {
		return true
	}
	r1, r2 := []rune(w1), []rune(w2)
	if len(r1) >= 5 && len(r2) >= 5 && intAbs(len(r1)-len(r2)) <= 1 {
		if title.LevenshteinRunes(w1, w2) <= 1 {
			return true
		}
	}
	return false
}

// CalculateTitleSimilarity calculates a comprehensive similarity score (0.0 to 1.0).
func CalculateTitleSimilarity(query, candidate string) float64 {
	// 1. Slash / pipe segment matching (e.g. "Сибирь 3 / Syberia 3 PC | by xatab" vs "Syberia 3")
	if strings.ContainsAny(query, "/\\|") {
		parts := strings.FieldsFunc(query, func(r rune) bool {
			return r == '/' || r == '\\' || r == '|'
		})
		if len(parts) > 1 {
			bestScore := 0.0
			for _, p := range parts {
				p = strings.TrimSpace(p)
				if p == "" {
					continue
				}
				if len(strings.Fields(NormalizeTitle(p))) < 1 {
					continue
				}
				lowerP := strings.ToLower(p)
				if strings.HasPrefix(lowerP, "build") || strings.HasPrefix(lowerP, "v") ||
					strings.HasPrefix(lowerP, "patch") || strings.HasPrefix(lowerP, "update") {
					continue
				}
				if subScore := CalculateTitleSimilarity(p, candidate); subScore > bestScore {
					bestScore = subScore
				}
			}
			if bestScore >= 0.70 {
				return bestScore
			}
		}
	}

	// 2. Bilingual Cyrillic / Latin matching
	if cyr, lat := ExtractBilingualParts(query); cyr != "" && lat != "" {
		scoreLat := CalculateTitleSimilarity(lat, candidate)
		scoreCyr := CalculateTitleSimilarity(cyr, candidate)
		if best := math.Max(scoreLat, scoreCyr); best >= 0.70 {
			return best
		}
	}

	score := scoreNormalizedPair(query, candidate, query, candidate)

	// 3. Fallback when Remake/Remaster modifier differs (e.g. "Silent Hill 2 Remake" vs "SILENT HILL 2" on Steam)
	if score < 0.95 {
		baseQ := title.SanitizeBaseTitle(query)
		baseC := title.SanitizeBaseTitle(candidate)
		if (baseQ != "" && baseQ != query) || (baseC != "" && baseC != candidate) {
			baseScore := scoreNormalizedPair(baseQ, baseC, query, candidate) * 0.95
			if baseScore > score {
				score = baseScore
			}
		}
	}

	return score
}

func scoreNormalizedPair(qInput, cInput, rawQ, rawC string) float64 {
	normQ := NormalizeTitle(qInput)
	normC := NormalizeTitle(cInput)

	if normQ == "" || normC == "" {
		return 0.0
	}

	addonMismatch := isAddonMismatch(rawQ, rawC)
	exactScore := 1.0
	if addonMismatch {
		exactScore = 0.30
	}

	if normQ == normC {
		return exactScore
	}
	if strings.ReplaceAll(normQ, " ", "") == strings.ReplaceAll(normC, " ", "") {
		return exactScore
	}

	qArabic := convertRomanNumerals(normQ, true)
	cArabic := convertRomanNumerals(normC, true)
	if qArabic == cArabic || strings.ReplaceAll(qArabic, " ", "") == strings.ReplaceAll(cArabic, " ", "") {
		return exactScore
	}

	qExpanded := NormalizeTitle(expandAcronyms(normQ))
	cExpanded := NormalizeTitle(expandAcronyms(normC))
	if qExpanded == cExpanded || strings.ReplaceAll(qExpanded, " ", "") == strings.ReplaceAll(cExpanded, " ", "") {
		return exactScore
	}

	scoreNormal := computeSimilarityTokens(qArabic, cArabic, normQ, normC, rawQ, rawC)
	if qExpanded != qArabic || cExpanded != cArabic {
		scoreExpanded := computeSimilarityTokens(qExpanded, cExpanded, qExpanded, cExpanded, rawQ, rawC)
		if scoreExpanded > scoreNormal {
			scoreNormal = scoreExpanded
		}
	}
	return scoreNormal
}

func computeSimilarityTokens(qStr, cStr, normQ, normC, rawQ, rawC string) float64 {
	qWords := strings.Fields(qStr)
	cWords := strings.Fields(cStr)

	if len(qWords) == 0 || len(cWords) == 0 {
		return 0.0
	}

	qNumbers := extractNumbers(qWords)
	cNumbers := extractNumbers(cWords)
	if hasNumberConflict(qNumbers, cNumbers) {
		return 0.20
	}

	matchedQ := 0
	matchedC := 0
	cMatchedIndices := make(map[int]bool)
	qMatchedPos := make([]int, 0, len(qWords))

	for _, qw := range qWords {
		for ci, cw := range cWords {
			if !cMatchedIndices[ci] && wordsMatch(qw, cw) {
				matchedQ++
				matchedC++
				cMatchedIndices[ci] = true
				qMatchedPos = append(qMatchedPos, ci)
				break
			}
		}
	}

	queryCoverage := float64(matchedQ) / float64(len(qWords))
	candidateCoverage := float64(matchedC) / float64(len(cWords))
	jaccard := float64(matchedQ) / float64(len(qWords)+len(cWords)-matchedQ)

	maxRunes := intMax(len([]rune(qStr)), len([]rune(cStr)))
	levSim := 1.0 - (float64(title.LevenshteinRunes(qStr, cStr)) / float64(maxRunes))
	if levSim < 0 {
		levSim = 0
	}

	// Check missing critical query words (e.g. "Ragnarok" in "God of War Ragnarok")
	hasMissingKeyWord := false
	for _, qw := range qWords {
		if isJunkWord(qw) {
			continue
		}
		found := false
		for _, cw := range cWords {
			if wordsMatch(qw, cw) {
				found = true
				break
			}
		}
		if !found && len([]rune(qw)) >= 5 {
			if _, err := strconv.Atoi(qw); err != nil {
				hasMissingKeyWord = true
			}
		}
	}

	isPrefixMatch := strings.HasPrefix(qStr, cStr) || strings.HasPrefix(normQ, normC) ||
		strings.HasPrefix(cStr, qStr) || strings.HasPrefix(normC, normQ)
	isContainsMatch := (len(cWords) >= 2 && (strings.Contains(normQ, normC) || strings.Contains(qStr, cStr))) ||
		(len(qWords) >= 2 && (strings.Contains(normC, normQ) || strings.Contains(cStr, qStr)))

	var score float64
	if queryCoverage >= 0.99 {
		if len(qWords) >= 2 {
			score = 0.85 + (0.15 * candidateCoverage)
		} else if len(cWords) == 1 {
			score = 1.0
		} else if isPrefixMatch && len([]rune(qWords[0])) >= 5 {
			score = 0.85 + (0.15 * candidateCoverage)
		} else {
			score = candidateCoverage
		}
	} else if candidateCoverage >= 0.99 {
		if isPrefixMatch && !hasMissingKeyWord {
			score = 0.92 + (0.08 * queryCoverage)
		} else if !hasMissingKeyWord {
			score = 0.85 + (0.15 * queryCoverage)
		} else if !isPrefixMatch && isContainsMatch && (len(cWords) >= 3 || len([]rune(normC)) >= 12) {
			score = 0.88 + (0.12 * queryCoverage)
		} else if len(cWords) >= 2 && !isPrefixMatch && strings.Contains(normQ, normC) {
			score = 0.80 + (0.15 * queryCoverage)
		} else {
			score = 0.45 + (0.10 * queryCoverage)
		}
	} else {
		score = (jaccard * 0.40) + (queryCoverage * 0.45) + (levSim * 0.15)
		for _, qw := range qWords {
			if isJunkWord(qw) {
				continue
			}
			found := false
			for _, cw := range cWords {
				if wordsMatch(qw, cw) {
					found = true
					break
				}
			}
			if !found && len([]rune(qw)) >= 5 {
				if _, err := strconv.Atoi(qw); err != nil {
					score *= 0.85
				}
			}
		}
	}

	// Positional order factor: demote jumbled word permutations when candidate is not already a contiguous substring
	if !isContainsMatch && !isPrefixMatch && len(qMatchedPos) >= 2 && len(qWords) >= 2 {
		inOrder := 0
		for i := 1; i < len(qMatchedPos); i++ {
			if qMatchedPos[i] > qMatchedPos[i-1] {
				inOrder++
			}
		}
		orderRatio := float64(inOrder) / float64(len(qMatchedPos)-1)
		if orderRatio < 1.0 {
			score *= 0.72 + (0.28 * orderRatio)
		}
	}

	if isAddonMismatch(rawQ, rawC) {
		score *= 0.30
	}

	return math.Min(1.0, math.Max(0.0, score))
}

func tokenizeAlphaNumLower(s string) map[string]bool {
	tokens := make(map[string]bool)
	var cur []rune
	flush := func() {
		if len(cur) > 0 {
			tokens[string(cur)] = true
			cur = cur[:0]
		}
	}
	for _, r := range strings.ToLower(s) {
		if unicode.IsLetter(r) || unicode.IsDigit(r) {
			cur = append(cur, r)
		} else {
			flush()
		}
	}
	flush()
	return tokens
}

// isAddonMismatch rejects non-game Steam entries (soundtracks, demos, DLCs) using strict word boundaries
// so titles containing "ost" as a substring (e.g. "Ghost of Tsushima", "Frostpunk", "Lost") are never penalized.
func isAddonMismatch(rawQ, rawC string) bool {
	qTokens := tokenizeAlphaNumLower(rawQ)
	cTokens := tokenizeAlphaNumLower(rawC)

	for tok := range addonSingleTokens {
		if cTokens[tok] && !qTokens[tok] {
			return true
		}
	}

	lowerC := strings.ToLower(rawC)
	lowerQ := strings.ToLower(rawQ)
	cMatches := addonPhraseRegex.FindAllString(lowerC, -1)
	for _, m := range cMatches {
		normPhrase := strings.Join(strings.Fields(m), " ")
		if !strings.Contains(lowerQ, normPhrase) {
			return true
		}
	}
	return false
}

func extractNumbers(words []string) []string {
	var nums []string
	for _, w := range words {
		if technicalNumberWords[w] {
			continue
		}
		isNum := len(w) > 0
		for _, r := range w {
			if !unicode.IsDigit(r) {
				isNum = false
				break
			}
		}
		if isNum {
			if n, err := strconv.Atoi(w); err == nil && n >= 1970 && n <= 2035 {
				continue
			}
			nums = append(nums, w)
		}
	}
	return nums
}

func hasNumberConflict(qNums, cNums []string) bool {
	if len(qNums) == 0 || len(cNums) == 0 {
		return false
	}
	qSet := make(map[string]bool, len(qNums))
	for _, n := range qNums {
		qSet[n] = true
	}
	cSet := make(map[string]bool, len(cNums))
	for _, n := range cNums {
		cSet[n] = true
	}

	allQInC := true
	for n := range qSet {
		if !cSet[n] {
			allQInC = false
			break
		}
	}
	if allQInC {
		return false
	}

	allCInQ := true
	for n := range cSet {
		if !qSet[n] {
			allCInQ = false
			break
		}
	}
	return !allCInQ
}

func intAbs(x int) int {
	if x < 0 {
		return -x
	}
	return x
}

func intMax(a, b int) int {
	if a > b {
		return a
	}
	return b
}
