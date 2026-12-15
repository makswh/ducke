package title

import (
	"html"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"unicode"
)

var (
	canonicalCache      sync.Map
	canonicalCacheCount int64
)

func isASCII(s string) bool {
	for i := 0; i < len(s); i++ {
		if s[i] >= 0x80 {
			return false
		}
	}
	return true
}

// StripCJKIfLatinOrCyrillic removes CJK ideographs/kana when the title also has a substantive Latin or Cyrillic name.
func StripCJKIfLatinOrCyrillic(s string) string {
	if isASCII(s) {
		return s
	}

	latinCyrCount := 0
	hasLongWord := false
	for _, word := range strings.Fields(s) {
		wCount := 0
		for _, r := range word {
			if (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || unicode.Is(unicode.Cyrillic, r) {
				wCount++
				latinCyrCount++
			}
		}
		if wCount >= 3 {
			hasLongWord = true
		}
	}

	if !hasLongWord && latinCyrCount < 4 {
		return s
	}

	var sb strings.Builder
	for _, r := range s {
		if unicode.Is(unicode.Han, r) ||
			unicode.Is(unicode.Hiragana, r) ||
			unicode.Is(unicode.Katakana, r) ||
			unicode.Is(unicode.Hangul, r) ||
			(r >= 0x3000 && r <= 0x303F) ||
			(r >= 0xFF00 && r <= 0xFFEF) {
			continue
		}
		sb.WriteRune(r)
	}
	res := strings.TrimSpace(sb.String())
	if res == "" {
		return s
	}
	return res
}

func stripReleaseWrapperTags(s string) string {
	if len(s) > 0 && (s[0] == '{' || s[0] == '[' || s[0] == '(') {
		s = platformPrefixPattern.ReplaceAllString(s, "")
	}
	trimmedEnd := strings.TrimRight(s, " \t\r\n")
	if len(trimmedEnd) > 0 {
		last := trimmedEnd[len(trimmedEnd)-1]
		if last == '}' || last == ']' || last == ')' {
			s = platformSuffixPattern.ReplaceAllString(trimmedEnd, "")
		}
	}

	if strings.ContainsAny(s, "|│l") {
		s = uploaderPipePattern.ReplaceAllString(s, "")
	}

	lower := strings.ToLower(s)
	if strings.Contains(lower, "scene") {
		s = sceneTagPattern.ReplaceAllString(s, " ")
		lower = strings.ToLower(s)
	}
	if strings.Contains(lower, "licen") || strings.Contains(s, "лицен") {
		s = licenseTagPattern.ReplaceAllString(s, " ")
		lower = strings.ToLower(s)
	}
	if strings.Contains(lower, "other") {
		s = otherTagPattern.ReplaceAllString(s, " ")
		lower = strings.ToLower(s)
	}
	if strings.Contains(lower, "gog") || strings.Contains(lower, "steamrip") {
		s = storeTagPattern.ReplaceAllString(s, " ")
		lower = strings.ToLower(s)
	}
	if (strings.Contains(lower, "архив") || strings.ContainsAny(lower, "hwsndyepcvfca")) && repackersTagPattern.MatchString(s) {
		if strings.Contains(lower, "от") || strings.Contains(lower, "by") {
			s = authorPrefixPattern.ReplaceAllString(s, " ")
			lower = strings.ToLower(s)
		}
		s = repackersTagPattern.ReplaceAllString(s, " ")
		lower = strings.ToLower(s)
	} else if strings.Contains(lower, "от") || strings.Contains(lower, "by") {
		s = authorPrefixPattern.ReplaceAllString(s, " ")
		lower = strings.ToLower(s)
	}
	if strings.Contains(lower, "r.g") || strings.Contains(lower, "rg") || strings.Contains(lower, "r. g") {
		s = rgGroupPattern.ReplaceAllString(s, " ")
		lower = strings.ToLower(s)
	}
	if strings.Contains(lower, "modded") || strings.Contains(s, "папка") {
		s = moddedTagPattern.ReplaceAllString(s, " ")
	}
	// Clean any bracket groups left mostly empty or containing only repack/lang/version tags
	if strings.ContainsAny(s, "[]()") {
		s = bracketTagPattern.ReplaceAllStringFunc(s, func(b string) string {
			inner := strings.TrimSpace(strings.Trim(b, "[](){}\t "))
			if inner == "" {
				return " "
			}
			lowInner := strings.ToLower(inner)
			if strings.Contains(lowInner, "repack") || strings.Contains(lowInner, "репак") ||
				strings.Contains(lowInner, "portable") || strings.Contains(lowInner, "gog") ||
				strings.Contains(lowInner, "rus") || strings.Contains(lowInner, "eng") ||
				strings.Contains(lowInner, "multi") || strings.Contains(lowInner, "dl") ||
				strings.Contains(lowInner, "steamrip") || strings.Contains(lowInner, "папка") {
				return " "
			}
			return b
		})
	}
	return s
}

func stripSizeResidues(s string) string {
	lower := strings.ToLower(s)
	if strings.Contains(lower, "gb") || strings.Contains(lower, "mb") || strings.Contains(lower, "tb") ||
		strings.Contains(lower, "kb") || strings.Contains(lower, "gib") || strings.Contains(lower, "mib") ||
		strings.Contains(lower, "tib") || strings.Contains(lower, "kib") ||
		strings.Contains(lower, "гб") || strings.Contains(lower, "мб") || strings.Contains(lower, "тб") {
		if strings.ContainsAny(s, "0123456789") {
			s = brokenSizePattern.ReplaceAllString(s, " ")
		}
		s = sizeTagPattern.ReplaceAllString(s, " ")
	}
	return s
}

func replaceSeparatorsPreservingAbbr(s string) string {
	var saved []string
	if strings.Contains(s, ".") {
		s = dottedAbbrPattern.ReplaceAllStringFunc(s, func(match string) string {
			idx := len(saved)
			saved = append(saved, match)
			return "\x00ABBR" + strconv.Itoa(idx) + "\x00"
		})
	}

	if strings.ContainsAny(s, "{}_.|") {
		s = strings.Map(func(r rune) rune {
			switch r {
			case '{', '}':
				return -1
			case '_', '.', '|':
				return ' '
			default:
				return r
			}
		}, s)
	}

	for idx, abbr := range saved {
		s = strings.ReplaceAll(s, "\x00ABBR"+strconv.Itoa(idx)+"\x00", abbr)
	}
	return s
}

// CleanDisplayTitle produces a clean human-readable game title while preserving abbreviations like S.T.A.L.K.E.R.
func CleanDisplayTitle(raw string) string {
	s := strings.TrimSpace(raw)
	if strings.Contains(s, "&") {
		s = html.UnescapeString(s)
	}
	if s == "" {
		return ""
	}

	s = StripCJKIfLatinOrCyrillic(s)
	s = stripReleaseWrapperTags(s)
	s = stripSizeResidues(s)
	s = replaceSeparatorsPreservingAbbr(s)

	if strings.ContainsAny(s, "0123456789") {
		s = brokenSizePattern.ReplaceAllString(s, " ")
	}

	return strings.Join(strings.Fields(s), " ")
}

// sanitizeSteamImpl cleans display titles for Steam API queries. If stripRemake is true, remake/remaster markers are also removed.
func sanitizeSteamImpl(title string, stripRemake bool) string {
	s := strings.TrimSpace(title)
	if s == "" {
		return ""
	}
	if strings.Contains(s, "&") {
		s = html.UnescapeString(s)
	}
	s = StripCJKIfLatinOrCyrillic(s)
	s = stripReleaseWrapperTags(s)

	if strings.ContainsAny(s, "[]{}()") {
		withoutBrackets := bracketTagPattern.ReplaceAllString(s, " ")
		if strings.TrimSpace(withoutBrackets) != "" {
			s = withoutBrackets
		}
	}

	s = stripSizeResidues(s)
	if strings.ContainsAny(s, "0123456789") {
		s = brokenSizePattern.ReplaceAllString(s, " ")
		if strings.ContainsAny(s, "/-.") {
			s = dateTagPattern.ReplaceAllString(s, " ")
		}
	}

	s = langTagPattern.ReplaceAllString(s, " ")
	if strings.Contains(strings.ToLower(s), "fix") {
		s = fixTagPattern.ReplaceAllString(s, " ")
	}
	s = addonTagPattern.ReplaceAllString(s, " ")
	s = versionTagPattern.ReplaceAllString(s, " ")
	s = editionTagPattern.ReplaceAllString(s, " ")
	if stripRemake {
		s = remakeTagPattern.ReplaceAllString(s, " ")
	}

	s = replaceSeparatorsPreservingAbbr(s)
	if strings.ContainsAny(s, "'’`\":+/\\|~-") {
		s = strings.Map(func(r rune) rune {
			switch r {
			case '\'', '’', '`', '"':
				return -1
			case '-', ':', '+', '/', '\\', '|', '~':
				return ' '
			default:
				return r
			}
		}, s)
	}

	cleaned := strings.Join(strings.Fields(s), " ")
	if cleaned == "" {
		return strings.TrimSpace(title)
	}
	return cleaned
}

// SanitizeForSteamSearch strips wrapper/repack/edition noise while keeping distinctive markers like Remake when possible.
func SanitizeForSteamSearch(title string) string {
	return sanitizeSteamImpl(title, false)
}

// SanitizeBaseTitle strips even remake/remaster/definitive suffixes for broad fallback searches.
func SanitizeBaseTitle(title string) string {
	return sanitizeSteamImpl(title, true)
}

// NormalizeForComparison normalizes a title into space-separated lowercase words suitable for similarity scoring.
func NormalizeForComparison(raw string) string {
	s := html.UnescapeString(strings.TrimSpace(raw))
	if s == "" {
		return ""
	}

	hasUpper := false
	hasDigit := false
	hasNonASCII := false
	for i := 0; i < len(s); i++ {
		b := s[i]
		if b >= 'A' && b <= 'Z' {
			hasUpper = true
		} else if b >= '0' && b <= '9' {
			hasDigit = true
		} else if b >= 0x80 {
			hasNonASCII = true
		}
	}

	if hasUpper {
		s = reCamelCaseA.ReplaceAllString(s, "$1 a $2")
		s = reCamelCase1.ReplaceAllString(s, "$1 $2")
	}

	if (strings.Contains(s, "S") || strings.Contains(s, "s")) && hasDigit {
		s = reSeasonRange.ReplaceAllString(s, " Season $1 and $2 ")
		s = reSeasonSingle.ReplaceAllString(s, " Season $1 ")
	}

	if hasUpper {
		s = strings.ToLower(s)
	}
	if hasNonASCII {
		s = strings.Map(FoldDiacritics, s)
	}
	if strings.Contains(s, "&") {
		s = strings.ReplaceAll(s, "&", " and ")
	}
	if strings.ContainsAny(s, "'’") {
		s = possessiveRegex.ReplaceAllString(s, "")
	}

	if strings.ContainsAny(s, "[]{}()") {
		withoutBrackets := bracketTagPattern.ReplaceAllString(s, " ")
		if strings.TrimSpace(withoutBrackets) != "" {
			s = withoutBrackets
		}
	}

	if hasDigit && strings.ContainsAny(s, "/-.") {
		s = dateTagPattern.ReplaceAllString(s, " ")
	}
	// Collapse 3+ letter dotted initialisms (e.g. "s.t.a.l.k.e.r." -> "stalker", "f.e.a.r." -> "fear")
	// while keeping 2-letter ones ("l.a." -> "l a") intact.
	if strings.Contains(s, ".") {
		s = dottedAbbrPattern.ReplaceAllStringFunc(s, func(match string) string {
			compact := strings.ReplaceAll(match, ".", "")
			if len([]rune(compact)) >= 3 {
				return compact
			}
			return strings.TrimSpace(strings.ReplaceAll(match, ".", " "))
		})
	}
	s = stripReleaseWrapperTags(s)
	s = fixTagPattern.ReplaceAllString(s, " ")
	s = addonTagPattern.ReplaceAllString(s, " ")
	s = versionTagPattern.ReplaceAllString(s, " ")
	s = editionTagPattern.ReplaceAllString(s, " ")

	if hasDigit {
		s = reDigLetter.ReplaceAllString(s, "$1 $2")
		s = reLetDigit.ReplaceAllString(s, "$1 $2")
	}

	s = strings.Map(func(r rune) rune {
		if unicode.IsLetter(r) || unicode.IsDigit(r) {
			return r
		}
		return ' '
	}, s)

	// Collapse runs of 4+ spaced single letters (e.g. "s t a l k e r" -> "stalker")
	rawWords := strings.Fields(s)
	words := collapseSpacedInitialisms(rawWords)
	if len(words) > 1 {
		filtered := make([]string, 0, len(words))
		for _, w := range words {
			if yr, err := strconv.Atoi(w); err == nil && yr >= 1970 && yr <= 2035 {
				continue
			}
			if IsCanonicalJunk(w) {
				continue
			}
			if w == "v" || w == "r" || w == "fix" {
				continue
			}
			filtered = append(filtered, w)
		}
		if len(filtered) > 0 {
			words = filtered
		}
	}

	return strings.Join(words, " ")
}

func isSingleLetterWord(w string) bool {
	rs := []rune(w)
	return len(rs) == 1 && unicode.IsLetter(rs[0])
}

func collapseSpacedInitialisms(words []string) []string {
	if len(words) < 4 {
		return words
	}
	out := make([]string, 0, len(words))
	i := 0
	for i < len(words) {
		if isSingleLetterWord(words[i]) {
			j := i + 1
			for j < len(words) && isSingleLetterWord(words[j]) {
				j++
			}
			if j-i >= 4 {
				out = append(out, strings.Join(words[i:j], ""))
				i = j
				continue
			}
		}
		out = append(out, words[i])
		i++
	}
	return out
}

// CanonicalKey generates a bounded-cached deterministic deduplication key for game titles.
// Unlike overly broad cleaners, it keeps distinctive tokens such as "remake", "origins", "world", and "legacy".
func CanonicalKey(raw string) string {
	if raw == "" {
		return ""
	}
	if val, ok := canonicalCache.Load(raw); ok {
		return val.(string)
	}
	res := NormalizeForComparison(raw)
	if atomic.LoadInt64(&canonicalCacheCount) < 100000 {
		if _, loaded := canonicalCache.LoadOrStore(raw, res); !loaded {
			atomic.AddInt64(&canonicalCacheCount, 1)
		}
	}
	return res
}
