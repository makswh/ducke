package title

import (
	"strings"
	"unicode"
)

var (
	RomanToArabic = map[string]string{
		"i": "1", "ii": "2", "iii": "3", "iv": "4", "v": "5",
		"vi": "6", "vii": "7", "viii": "8", "ix": "9", "x": "10",
		"xi": "11", "xii": "12", "xiii": "13", "xiv": "14", "xv": "15",
	}

	ArabicToRoman = map[string]string{
		"1": "i", "2": "ii", "3": "iii", "4": "iv", "5": "v",
		"6": "vi", "7": "vii", "8": "viii", "9": "ix", "10": "x",
		"11": "xi", "12": "xii", "13": "xiii", "14": "xiv", "15": "xv",
	}

	AcronymExpansions = map[string]string{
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
		"de":   "definitive edition",
		"ee":   "enhanced edition",
		"goty": "game of the year",
	}

	ruGameAliases = map[string]string{
		"ведьмак":         "witcher",
		"киберпанк":       "cyberpunk",
		"скайрим":         "skyrim",
		"обливион":        "oblivion",
		"морровинд":       "morrowind",
		"фоллаут":         "fallout",
		"сталкер":         "stalker",
		"гта":             "grand theft auto",
		"метро":           "metro",
		"сибирь":          "syberia",
		"призрак цусимы":  "ghost of tsushima",
		"одни из нас":     "the last of us",
		"бог войны":       "god of war",
		"ассасин":         "assassins creed",
		"душа":            "dark souls",
		"темные души":     "dark souls",
		"тёмные души":     "dark souls",
		"обитель зла":     "resident evil",
		"тихий холм":      "silent hill",
		"смертельная битва": "mortal kombat",
		"диабло":          "diablo",
		"дум":             "doom",
		"халф лайф":       "half life",
		"портал":          "portal",
		"мафия":           "mafia",
		"варкрафт":        "warcraft",
		"старкрафт":       "starcraft",
		"биошок":          "bioshock",
		"дисхоноред":      "dishonored",
		"элден ринг":      "elden ring",
		"хогвартс":        "hogwarts",
		"человек паук":    "spider man",
		"стражи галактики": "guardians of the galaxy",
	}

	cyrillicTranslitMap = map[rune]string{
		'а': "a", 'б': "b", 'в': "v", 'г': "g", 'д': "d",
		'е': "e", 'ё': "e", 'ж': "zh", 'з': "z", 'и': "i",
		'й': "y", 'к': "k", 'л': "l", 'м': "m", 'н': "n",
		'о': "o", 'п': "p", 'р': "r", 'с': "s", 'т': "t",
		'у': "u", 'ф': "f", 'х': "kh", 'ц': "ts", 'ч': "ch",
		'ш': "sh", 'щ': "shch", 'ъ': "", 'ы': "y", 'ь': "",
		'э': "e", 'ю': "yu", 'я': "ya",
	}
)

// ExpandAcronyms replaces known gaming abbreviations with full franchise names.
func ExpandAcronyms(text string) string {
	words := strings.Fields(text)
	expanded := make([]string, 0, len(words))
	for _, w := range words {
		if exp, ok := AcronymExpansions[w]; ok {
			expanded = append(expanded, exp)
		} else {
			expanded = append(expanded, w)
		}
	}
	return strings.Join(expanded, " ")
}

// ConvertRomanNumerals converts standalone Roman numerals to Arabic digits or vice versa.
func ConvertRomanNumerals(text string, toArabic bool) string {
	words := strings.Fields(text)
	for i, w := range words {
		if toArabic {
			if num, ok := RomanToArabic[w]; ok {
				words[i] = num
			}
		} else {
			if rom, ok := ArabicToRoman[w]; ok {
				words[i] = rom
			}
		}
	}
	return strings.Join(words, " ")
}

// ExtractBilingualParts splits mixed Cyrillic/Latin titles like "Сибирь 3 Syberia 3".
func ExtractBilingualParts(title string) (cyrillicPart string, latinPart string) {
	words := strings.Fields(title)
	if len(words) < 2 {
		return "", ""
	}

	type scriptType int
	const (
		scriptNeutral scriptType = iota
		scriptCyrillic
		scriptLatin
	)

	hasCyrillic := false
	hasLatin := false
	scripts := make([]scriptType, len(words))

	for i, w := range words {
		hasC := false
		hasL := false
		for _, r := range w {
			if unicode.Is(unicode.Cyrillic, r) {
				hasC = true
				hasCyrillic = true
			} else if (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') {
				hasL = true
				hasLatin = true
			}
		}
		switch {
		case hasC:
			scripts[i] = scriptCyrillic
		case hasL:
			scripts[i] = scriptLatin
		default:
			scripts[i] = scriptNeutral
		}
	}

	if !hasCyrillic || !hasLatin {
		return "", ""
	}

	firstScript := scriptNeutral
	transitionIdx := -1
	for i, sc := range scripts {
		if sc == scriptNeutral {
			continue
		}
		if firstScript == scriptNeutral {
			firstScript = sc
		} else if sc != firstScript {
			transitionIdx = i
			break
		}
	}

	if transitionIdx <= 0 {
		return "", ""
	}

	p1 := strings.TrimSpace(strings.Join(words[:transitionIdx], " "))
	p2 := strings.TrimSpace(strings.Join(words[transitionIdx:], " "))
	if firstScript == scriptCyrillic {
		return p1, p2
	}
	return p2, p1
}

// TransliterateCyrillicToLatin converts Cyrillic titles into Latin search fallbacks using curated game aliases first.
func TransliterateCyrillicToLatin(text string) string {
	lower := strings.ToLower(strings.TrimSpace(text))
	if lower == "" {
		return ""
	}
	// Check multi-word game aliases first
	replaced := lower
	for ru, en := range ruGameAliases {
		if strings.Contains(replaced, ru) {
			replaced = strings.ReplaceAll(replaced, ru, en)
		}
	}

	var sb strings.Builder
	for _, r := range replaced {
		if lat, ok := cyrillicTranslitMap[r]; ok {
			sb.WriteString(lat)
		} else {
			sb.WriteRune(r)
		}
	}
	return strings.Join(strings.Fields(sb.String()), " ")
}

// LevenshteinRunes computes rune-accurate edit distance between two UTF-8 strings.
func LevenshteinRunes(s, t string) int {
	rs := []rune(s)
	rt := []rune(t)
	if len(rs) == 0 {
		return len(rt)
	}
	if len(rt) == 0 {
		return len(rs)
	}

	prev := make([]int, len(rt)+1)
	curr := make([]int, len(rt)+1)
	for j := 0; j <= len(rt); j++ {
		prev[j] = j
	}

	for i := 1; i <= len(rs); i++ {
		curr[0] = i
		for j := 1; j <= len(rt); j++ {
			cost := 1
			if rs[i-1] == rt[j-1] {
				cost = 0
			}
			del := prev[j] + 1
			ins := curr[j-1] + 1
			sub := prev[j-1] + cost
			best := del
			if ins < best {
				best = ins
			}
			if sub < best {
				best = sub
			}
			curr[j] = best
		}
		prev, curr = curr, prev
	}
	return prev[len(rt)]
}
