package remote

import "gamevault/pkg/title"

// CanonicalJunkWords aliases pkg/title's canonical junk token table.
var CanonicalJunkWords = title.CanonicalJunkWords

// IsCanonicalJunk checks if a normalized lowercase token is tracker/repacker noise.
func IsCanonicalJunk(w string) bool {
	return title.IsCanonicalJunk(w)
}

// FoldDiacritics folds accented characters into ASCII equivalents.
func FoldDiacritics(r rune) rune {
	return title.FoldDiacritics(r)
}

// CleanCanonicalKey delegates to pkg/title.CanonicalKey for unified deduplication.
func CleanCanonicalKey(raw string) string {
	return title.CanonicalKey(raw)
}
