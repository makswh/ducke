package title

import (
	"regexp"
	"strings"
)

var (
	// Dotted initialisms like S.T.A.L.K.E.R., L.A., N.O.V.A., F.E.A.R.
	dottedAbbrPattern = regexp.MustCompile(`\b(?:[A-Za-zА-Яа-яЁё]\.){2,}[A-Za-zА-Яа-яЁё]?\.?`)

	// Bracketed tags: [RePack], (2024), {LINUX}
	bracketTagPattern = regexp.MustCompile(`\[.*?\]|\(.*?\)|[\{\}]`)

	// Platform prefixes and suffixes
	platformPrefixPattern = regexp.MustCompile(`(?i)^[\{\[\(]\s*(linux|win|windows|mac|macos|pc|gog|steam|portable|repack|native|unpack|unpacked)\s*[\}\]\)]\s*`)
	platformSuffixPattern = regexp.MustCompile(`(?i)\s*[\{\[\(]\s*(linux|win|windows|mac|macos|pc|gog|steam|portable|repack|native|unpack|unpacked)\s*[\}\]\)]$`)

	// Release dates: 2024-01-15, 12.04.2023, 2020/05/01
	dateTagPattern = regexp.MustCompile(`(?i)\b(\d{1,4}[/\-.]\d{1,2}[/\-.]\d{1,4})\b`)

	// Version tags: v1.0, v.1.2.3, vv.1.0, ver 1.2, build 12345, patch 4, update 2, hotfix
	versionTagPattern = regexp.MustCompile(`(?i)\b(v+[._\s]*\d+([._\s\-]\d+)*[a-z]?|ver[._\s]*\d+|build\s*\d+|patch\s*\d+|update\s*\d*|hotfix)\b`)

	// Addons, DLCs, soundtracks, supporter packs
	addonTagPattern = regexp.MustCompile(`(?i)(\+\s*\d*\s*dlcs?|\b\d+\s*dlcs?\b|\bdlcs?\b|\bexpansion(\s+pack)?\b|\bsupporter\s+pack\b|\bseason\s+pass\b|\bsoundtrack\b|\bost\b|\bbonus(\s+content)?\b)`)

	// OS / game fix tags
	fixTagPattern = regexp.MustCompile(`(?i)((\+\s*)?(windows|win)\s*\d*\s*fix|\bfix\b|\bhotfix\b)`)

	// Non-remake edition markers stripped during display/Steam base search
	editionTagPattern = regexp.MustCompile(`(?i)\b(deluxe(\s+edition)?|ultimate(\s+edition)?|goty(\s+edition)?|game\s+of\s+the\s+year(\s+edition)?|collector('s)?\s+edition|remastered|enhanced(\s+edition)?|gold(\s+edition)?|director('s)?\s+cut|complete(\s+edition)?|definitive(\s+edition)?|special(\s+edition)?|anniversary(\s+edition)?|legendary(\s+edition)?|digital(\s+edition)?|premium(\s+edition)?|standard(\s+edition)?|save\s+the\s+world(\s+edition)?|scooby\s+bundle|bundle|repack|portable|multi\d*|selective\s+download|unpacked|rip|steamrip|bonus|edition)\b`)

	// Remaster / remake / HD tags stripped ONLY when falling back to base franchise title
	remakeTagPattern = regexp.MustCompile(`(?i)\b(remake|remastered|remaster|reboot|hd(\s+edition)?|definitive(\s+edition)?)\b`)

	// Scene, license, store, tracker residue patterns
	sceneTagPattern   = regexp.MustCompile(`(?i)\bscene(\s+[a-z0-9_]+)?\b`)
	licenseTagPattern = regexp.MustCompile(`(?i)(?:^|[\s_])(licen[sc]e|лицензия)(?:\s+gog)?(?:$|[\s_])`)
	otherTagPattern   = regexp.MustCompile(`(?i)\bother(?:['’]?s|\s+s)?\b`)
	storeTagPattern   = regexp.MustCompile(`(?i)\b(gog|steamrip)\b`)

	// Uploader suffix pipes e.g. "| от xatab", "2009 l R G Origins", "| cdman"
	uploaderPipePattern = regexp.MustCompile(`(?i)(?:(?:\b(19\d\d|20\d\d)\s*)?[|│]|(?:\b(19\d\d|20\d\d)\s+)l)\s*(от|by|r\.?\s*g\.?|serega|cdman|fenixx|xatab|decepticon|fitgirl|dodi|canek|chupacabra).*$`)

	// Repackers and scene groups (strictly safe identifiers; never generic game words like origins/world/legacy)
	repackersTagPattern = regexp.MustCompile(`(?i)\b(hardwaremining|wanterlude|selezen|necros|dixen\d*|yaroslav\d*|exrow|pioneer|cdman|voices\d*|fenixx|canek\d*|chupacabra|alteriwnet|serega(\s*lus)?|fitgirl|dodi|xatab|decepticon|elamigos|choptik|codex|skidrow|plaza|razor1911|empress|fairlight|tenoke|tinyiso|archive)\b|(?:^|[\s_])архив(?:$|[\s_])`)

	authorPrefixPattern = regexp.MustCompile(`(?i)(?:^|[\s|│])(от|by)\s+[\p{L}\p{N}_]+`)
	rgGroupPattern      = regexp.MustCompile(`(?i)\b(?:r\.?\s*g\.?\s+(?:mechanics|механики|origins|catalyst|element\s+arts|recoding|steamgames|freedom|ilita|games)|r\.g\.\s+[\p{L}\p{N}_]+)\b`)
	moddedTagPattern    = regexp.MustCompile(`(?i)\b(modded\s+by\s+[\p{L}\p{N}_]+|папка\s+игры)\b`)

	// Mid-string size tags e.g. "2.7.5GB", "80.1GB", "2.75 GiB", "15 ГБ"
	sizeTagPattern    = regexp.MustCompile(`(?i)(?:^|[\s_\[\(\{-])(\d+(?:[.,]\d+)*)\s*(TiB|GiB|MiB|KiB|TB|GB|MB|KB|B|ТБ|ГБ|МБ|КБ|Б)(?:$|[\s_\]\)\}-])`)
	brokenSizePattern = regexp.MustCompile(`(?i)\b\d+(?:\s+\d+)+\s*(TiB|GiB|MiB|KiB|TB|GB|MB|KB|B|ТБ|ГБ|МБ|КБ|Б)\b`)
	langTagPattern    = regexp.MustCompile(`(?i)\b(rus|eng|multi\d*)\b`)

	// Normalization & case splitting helpers
	reDigLetter     = regexp.MustCompile(`(\d)([a-zA-Z])`)
	reLetDigit      = regexp.MustCompile(`([a-zA-Z])(\d)`)
	possessiveRegex = regexp.MustCompile(`(?i)['’]s\b`)
	reCamelCaseA    = regexp.MustCompile(`\b([A-Z]?[a-z]+)A([A-Z]{2,})\b`)
	reCamelCase1    = regexp.MustCompile(`([a-z])([A-Z])`)
	reSeasonRange   = regexp.MustCompile(`(?i)\b[sS](\d+)\s*[&+\-]\s*(\d+)\b`)
	reSeasonSingle  = regexp.MustCompile(`(?i)\b[sS](\d+)\b`)
)

// CanonicalJunkWords contains release group, tracker noise, and generic wrapper tokens.
// Real title words like "origins", "world", "legacy", "save", "pack", "digital" are intentionally omitted.
var CanonicalJunkWords = map[string]bool{
	"the": true, "a": true, "an": true,
	"repack": true, "репак": true, "rip": true, "рип": true, "steamrip": true,
	"xatab": true, "хатаб": true, "fitgirl": true, "dodi": true, "decepticon": true,
	"механики": true, "choptik": true, "elamigos": true, "codex": true, "cpi": true,
	"prophet": true, "skidrow": true, "plaza": true, "razor1911": true, "flt": true,
	"empress": true, "gog": true, "rus": true, "eng": true, "linux": true, "win": true,
	"windows": true, "mac": true, "macos": true, "pc": true, "native": true, "portable": true,
	"unpacked": true, "лицензия": true, "пиратка": true, "сборка": true, "папка": true,
	"игры": true, "таблетка": true, "вшита": true, "русификатор": true, "озвучка": true,
	"текст": true, "от": true, "by": true, "версия": true,
	"edition": true, "deluxe": true, "ultimate": true, "goty": true, "remastered": true,
	"remaster": true, "complete": true, "definitive": true, "anniversary": true,
	"dlc": true, "dlcs": true, "fix": true, "hotfix": true, "supporter": true,
	"bundle": true, "bonus": true, "update": true, "patch": true, "build": true,
	"multi": true, "selective": true, "download": true,
	"season": true, "pass": true, "v": true, "vv": true, "ver": true,
	"scene": true, "rune": true, "tenoke": true, "tinyiso": true, "fairlight": true,
	"doge": true, "license": true, "licence": true, "other": true, "others": true,
	"hardwaremining": true, "hardware": true, "mining": true, "wanterlude": true,
	"selezen": true, "necros": true, "exrow": true, "pioneer": true, "cdman": true,
	"fenixx": true, "alteriwnet": true, "iwnet": true, "архив": true, "archive": true,
	"serega": true, "lus": true, "canek": true, "chupacabra": true, "recoding": true,
}

// IsCanonicalJunk checks if a normalized lowercase token is release noise.
func IsCanonicalJunk(w string) bool {
	if CanonicalJunkWords[w] {
		return true
	}
	if strings.HasPrefix(w, "dixen") || strings.HasPrefix(w, "yaroslav") ||
		strings.HasPrefix(w, "voices") || strings.HasPrefix(w, "canek") {
		return true
	}
	return false
}

// FoldDiacritics converts accented Latin characters into ASCII equivalents.
func FoldDiacritics(r rune) rune {
	switch r {
	case 'ō', 'ò', 'ó', 'ô', 'õ', 'ö', 'ø', 'ő':
		return 'o'
	case 'ē', 'è', 'é', 'ê', 'ë', 'ě', 'ę':
		return 'e'
	case 'ā', 'à', 'á', 'â', 'ã', 'ä', 'å', 'ą':
		return 'a'
	case 'ī', 'ì', 'í', 'î', 'ï', 'ı':
		return 'i'
	case 'ū', 'ù', 'ú', 'û', 'ü', 'ů', 'ű':
		return 'u'
	case 'ñ', 'ń':
		return 'n'
	case 'ç', 'ć', 'č':
		return 'c'
	case 'š', 'ś':
		return 's'
	case 'ž', 'ź', 'ż':
		return 'z'
	case 'ý', 'ÿ':
		return 'y'
	case 'ř':
		return 'r'
	case 'ß':
		return 's'
	}
	return r
}
