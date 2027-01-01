package database

import (
	"strings"
	"unicode"
)

// BuildFTS5MatchQuery converts user input into a safe FTS5 prefix MATCH expression.
// Only Unicode letters and digits are kept, capped at 8 tokens to avoid pathological queries.
func BuildFTS5MatchQuery(raw string) string {
	const maxTokens = 8
	var tokens []string
	var cur strings.Builder

	flush := func() {
		if cur.Len() == 0 {
			return
		}
		if len(tokens) < maxTokens {
			tokens = append(tokens, `"`+strings.ToLower(cur.String())+`"*`)
		}
		cur.Reset()
	}

	for _, r := range raw {
		if unicode.IsLetter(r) || unicode.IsNumber(r) {
			cur.WriteRune(r)
		} else {
			flush()
			if len(tokens) >= maxTokens {
				break
			}
		}
	}
	flush()

	if len(tokens) == 0 {
		return ""
	}
	return strings.Join(tokens, " AND ")
}

// SearchGameIDsFTS executes an indexed FTS5 prefix search over games_fts and returns
// matching game row IDs ordered by BM25 relevance (clean_title > search_title > raw_name).
func (d *Database) SearchGameIDsFTS(rawQuery string, limit int) ([]int64, error) {
	if d == nil || d.db == nil {
		return nil, nil
	}
	matchExpr := BuildFTS5MatchQuery(rawQuery)
	if matchExpr == "" {
		return nil, nil
	}
	if limit <= 0 {
		limit = 2000
	} else if limit > 10000 {
		limit = 10000
	}

	rows, err := d.db.Query(`
		SELECT rowid
		FROM games_fts
		WHERE games_fts MATCH ?
		ORDER BY bm25(games_fts, 4.0, 1.0, 2.0)
		LIMIT ?
	`, matchExpr, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	ids := make([]int64, 0)
	for rows.Next() {
		var id int64
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		ids = append(ids, id)
	}
	return ids, rows.Err()
}
