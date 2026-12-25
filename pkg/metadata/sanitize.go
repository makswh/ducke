package metadata

import (
	"bytes"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"sort"
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/zeebo/blake3"
	"golang.org/x/net/html"
	"golang.org/x/net/html/atom"

	"gamevault/pkg/database"
	"gamevault/pkg/remote"
)

const (
	maxMediaURLLen        = 2048
	maxTitleRunes         = 256
	maxShortDescBytes     = 4096
	maxDetailedDescBytes  = 65536
	maxPCReqBytes         = 16384
	maxScreenshots        = 30
	maxMovies             = 10
	maxGenres             = 20
	maxTags               = 30
	maxDevsPubs           = 15
	maxShortItemBytes     = 64
	maxMappingFieldRunes  = 200
	maxReviewsPerPage     = 20
	maxReviewTextBytes    = 16384
	maxReviewCursorBytes  = 256
	maxFutureSkewSeconds  = 300
	maxImageAltRunes      = 200
)

var allowedMediaHosts = map[string]struct{}{
	"shared.steamstatic.com":        {},
	"shared.akamai.steamstatic.com": {},
	"cdn.akamai.steamstatic.com":    {},
	"cdn.cloudflare.steamstatic.com": {},
	"video.akamai.steamstatic.com":  {},
	"steamcdn-a.akamaihd.net":       {},
	"media.steampowered.com":        {},
	"avatars.steamstatic.com":       {},
	"avatars.akamai.steamstatic.com": {},
	"cdn2.steamgriddb.com":          {},
	"cdn.steamgriddb.com":           {},
}

var allowedSteamLinkHosts = map[string]struct{}{
	"store.steampowered.com": {},
	"steamcommunity.com":     {},
}

var dropSubtreeTags = map[string]struct{}{
	"script": {}, "style": {}, "iframe": {}, "object": {}, "embed": {},
	"svg": {}, "math": {}, "form": {}, "input": {}, "button": {},
	"textarea": {}, "select": {}, "meta": {}, "link": {}, "base": {},
	"template": {}, "noscript": {},
}

var allowedHTMLTags = map[string]struct{}{
	"p": {}, "br": {}, "b": {}, "strong": {}, "i": {}, "em": {}, "u": {}, "s": {},
	"ul": {}, "ol": {}, "li": {}, "h1": {}, "h2": {}, "h3": {}, "h4": {}, "h5": {}, "h6": {},
	"div": {}, "span": {}, "blockquote": {}, "hr": {}, "table": {}, "thead": {}, "tbody": {},
	"tr": {}, "th": {}, "td": {}, "a": {}, "img": {},
}

var voidHTMLTags = map[string]struct{}{
	"br": {}, "hr": {}, "img": {},
}

// CanonicalizeMediaURL normalizes Steam/SGDB media URLs and enforces an HTTPS-only host allowlist.
func CanonicalizeMediaURL(raw string) (string, bool) {
	s := strings.TrimSpace(raw)
	if s == "" || len(s) > maxMediaURLLen {
		return "", false
	}
	for _, r := range s {
		if r < 0x20 || r == 0x7f {
			return "", false
		}
	}
	if strings.HasPrefix(s, "//") {
		s = "https:" + s
	} else if strings.HasPrefix(strings.ToLower(s), "http://") {
		s = "https://" + s[len("http://"):]
	}

	u, err := url.Parse(s)
	if err != nil {
		return "", false
	}
	if !strings.EqualFold(u.Scheme, "https") {
		return "", false
	}
	if u.User != nil {
		return "", false
	}
	host := strings.ToLower(u.Hostname())
	if host == "" {
		return "", false
	}
	if port := u.Port(); port != "" && port != "443" {
		return "", false
	}
	switch host {
	case "shared.fastly.steamstatic.com":
		host = "shared.steamstatic.com"
	case "cdn.fastly.steamstatic.com":
		host = "cdn.akamai.steamstatic.com"
	case "video.fastly.steamstatic.com":
		host = "video.akamai.steamstatic.com"
	}
	if _, ok := allowedMediaHosts[host]; !ok {
		return "", false
	}
	u.Scheme = "https"
	u.Host = host
	u.Fragment = ""
	if u.Path == "" {
		return "", false
	}
	return u.String(), true
}

func isAllowedSteamLinkURL(raw string) (string, bool) {
	s := strings.TrimSpace(raw)
	if s == "" || len(s) > maxMediaURLLen {
		return "", false
	}
	u, err := url.Parse(s)
	if err != nil || u.User != nil {
		return "", false
	}
	if !strings.EqualFold(u.Scheme, "https") {
		return "", false
	}
	host := strings.ToLower(u.Hostname())
	if _, ok := allowedSteamLinkHosts[host]; !ok {
		return "", false
	}
	if port := u.Port(); port != "" && port != "443" {
		return "", false
	}
	u.Scheme = "https"
	u.Host = host
	u.Fragment = ""
	return u.String(), true
}

// SanitizeSteamHTML parses HTML strictly and emits only safe allowlisted formatting tags and attributes.
func SanitizeSteamHTML(raw string) string {
	if strings.TrimSpace(raw) == "" {
		return ""
	}
	bodyCtx := &html.Node{
		Type:     html.ElementNode,
		DataAtom: atom.Body,
		Data:     "body",
	}
	nodes, err := html.ParseFragment(strings.NewReader(raw), bodyCtx)
	if err != nil {
		return html.EscapeString(stripControlChars(raw))
	}
	var buf bytes.Buffer
	for _, n := range nodes {
		renderSafeNode(&buf, n)
	}
	return buf.String()
}

func renderSafeNode(buf *bytes.Buffer, n *html.Node) {
	if n == nil {
		return
	}
	switch n.Type {
	case html.TextNode:
		buf.WriteString(html.EscapeString(stripControlChars(n.Data)))
	case html.ElementNode:
		tag := strings.ToLower(n.Data)
		if _, drop := dropSubtreeTags[tag]; drop {
			return
		}
		if _, ok := allowedHTMLTags[tag]; !ok {
			for c := n.FirstChild; c != nil; c = c.NextSibling {
				renderSafeNode(buf, c)
			}
			return
		}
		if tag == "img" {
			var safeSrc string
			var altText string
			for _, attr := range n.Attr {
				if strings.EqualFold(attr.Key, "src") {
					if u, ok := CanonicalizeMediaURL(attr.Val); ok {
						safeSrc = u
					}
				} else if strings.EqualFold(attr.Key, "alt") {
					altText = truncateRunes(stripControlChars(attr.Val), maxImageAltRunes)
				}
			}
			if safeSrc == "" {
				return
			}
			buf.WriteString(`<img src="`)
			buf.WriteString(html.EscapeString(safeSrc))
			buf.WriteString(`"`)
			if altText != "" {
				buf.WriteString(` alt="`)
				buf.WriteString(html.EscapeString(altText))
				buf.WriteString(`"`)
			}
			buf.WriteString(" />")
			return
		}
		buf.WriteByte('<')
		buf.WriteString(tag)
		switch tag {
		case "a":
			for _, attr := range n.Attr {
				if strings.EqualFold(attr.Key, "href") {
					if safeHref, ok := isAllowedSteamLinkURL(attr.Val); ok {
						buf.WriteString(` href="`)
						buf.WriteString(html.EscapeString(safeHref))
						buf.WriteString(`"`)
					}
					break
				}
			}
			buf.WriteString(` rel="noopener noreferrer" target="_blank"`)
		}
		if _, isVoid := voidHTMLTags[tag]; isVoid {
			buf.WriteString(" />")
			return
		}
		buf.WriteByte('>')
		for c := n.FirstChild; c != nil; c = c.NextSibling {
			renderSafeNode(buf, c)
		}
		buf.WriteString("</")
		buf.WriteString(tag)
		buf.WriteByte('>')
	}
}

func stripControlChars(s string) string {
	var b strings.Builder
	b.Grow(len(s))
	for _, r := range s {
		if r == '\n' || r == '\r' || r == '\t' || !unicode.IsControl(r) {
			b.WriteRune(r)
		}
	}
	return b.String()
}

func truncateRunes(s string, maxRunes int) string {
	s = strings.TrimSpace(s)
	if maxRunes <= 0 || utf8.RuneCountInString(s) <= maxRunes {
		return s
	}
	rs := []rune(s)
	return strings.TrimSpace(string(rs[:maxRunes]))
}

func truncateBytes(s string, maxBytes int) string {
	if maxBytes <= 0 || len(s) <= maxBytes {
		return s
	}
	cut := maxBytes
	for cut > 0 && !utf8.RuneStart(s[cut]) {
		cut--
	}
	return s[:cut]
}

func sanitizeStringList(in []string, maxItems, maxItemBytes int) []string {
	if len(in) == 0 {
		return []string{}
	}
	out := make([]string, 0, min(len(in), maxItems))
	seen := make(map[string]struct{}, min(len(in), maxItems))
	for _, raw := range in {
		if len(out) >= maxItems {
			break
		}
		val := strings.TrimSpace(stripControlChars(raw))
		if val == "" {
			continue
		}
		val = truncateBytes(val, maxItemBytes)
		k := strings.ToLower(val)
		if _, dup := seen[k]; dup {
			continue
		}
		seen[k] = struct{}{}
		out = append(out, val)
	}
	return out
}

// ValidateAndSanitizeP2PMetadata enforces schema limits, HTML sanitization, and strict CDN allowlists.
func ValidateAndSanitizeP2PMetadata(in *database.SteamMetadata) (*database.SteamMetadata, error) {
	if in == nil || in.AppID == 0 {
		return nil, errors.New("invalid appId")
	}
	title := truncateRunes(stripControlChars(in.Title), maxTitleRunes)
	if title == "" {
		return nil, errors.New("empty metadata title")
	}

	out := &database.SteamMetadata{
		AppID:               in.AppID,
		Title:               title,
		ShortDescription:    SanitizeSteamHTML(truncateBytes(in.ShortDescription, maxShortDescBytes)),
		DetailedDescription: SanitizeSteamHTML(truncateBytes(in.DetailedDescription, maxDetailedDescBytes)),
		PCRequirements:      SanitizeSteamHTML(truncateBytes(in.PCRequirements, maxPCReqBytes)),
		Genres:              sanitizeStringList(in.Genres, maxGenres, maxShortItemBytes),
		Tags:                sanitizeStringList(in.Tags, maxTags, maxShortItemBytes),
		Developers:          sanitizeStringList(in.Developers, maxDevsPubs, maxShortItemBytes),
		Publishers:          sanitizeStringList(in.Publishers, maxDevsPubs, maxShortItemBytes),
		ReleaseDate:         truncateBytes(stripControlChars(in.ReleaseDate), maxShortItemBytes),
		ControllerSupport:   truncateBytes(strings.ToLower(strings.TrimSpace(in.ControllerSupport)), 16),
		ReviewScoreDesc:     truncateBytes(stripControlChars(in.ReviewScoreDesc), maxShortItemBytes),
		MetacriticScore:     in.MetacriticScore,
		ReviewPercent:       in.ReviewPercent,
		TotalReviews:        in.TotalReviews,
		TotalPositive:       in.TotalPositive,
		CachedAt:            in.CachedAt,
	}

	switch out.ControllerSupport {
	case "full", "partial", "none", "":
	default:
		out.ControllerSupport = ""
	}
	if out.MetacriticScore < 0 || out.MetacriticScore > 100 {
		out.MetacriticScore = 0
	}
	if out.ReviewPercent < 0 || out.ReviewPercent > 100 {
		out.ReviewPercent = 0
	}
	if out.TotalReviews < 0 {
		out.TotalReviews = 0
	}
	if out.TotalPositive < 0 || out.TotalPositive > out.TotalReviews {
		out.TotalPositive = 0
	}
	now := time.Now().Unix()
	if out.CachedAt <= 0 || out.CachedAt > now+maxFutureSkewSeconds {
		out.CachedAt = now
	}

	if u, ok := CanonicalizeMediaURL(in.HeaderImage); ok {
		out.HeaderImage = u
	}
	if u, ok := CanonicalizeMediaURL(in.CapsuleImage); ok {
		out.CapsuleImage = u
	}
	if u, ok := CanonicalizeMediaURL(in.BackgroundImage); ok {
		out.BackgroundImage = u
	}
	if u, ok := CanonicalizeMediaURL(in.IconURL); ok {
		out.IconURL = u
	}

	out.Screenshots = make([]string, 0, min(len(in.Screenshots), maxScreenshots))
	for _, raw := range in.Screenshots {
		if len(out.Screenshots) >= maxScreenshots {
			break
		}
		if u, ok := CanonicalizeMediaURL(raw); ok {
			out.Screenshots = append(out.Screenshots, u)
		}
	}

	out.Movies = make([]database.SteamMovie, 0, min(len(in.Movies), maxMovies))
	for _, m := range in.Movies {
		if len(out.Movies) >= maxMovies {
			break
		}
		clean := database.SteamMovie{
			ID:   m.ID,
			Name: truncateRunes(stripControlChars(m.Name), 120),
		}
		if u, ok := CanonicalizeMediaURL(m.Thumbnail); ok {
			clean.Thumbnail = u
		}
		if u, ok := CanonicalizeMediaURL(m.MP4); ok {
			clean.MP4 = u
		}
		if u, ok := CanonicalizeMediaURL(m.Webm); ok {
			clean.Webm = u
		}
		if u, ok := CanonicalizeMediaURL(m.HLS); ok {
			clean.HLS = u
		}
		if clean.HLS != "" || clean.MP4 != "" || clean.Webm != "" {
			out.Movies = append(out.Movies, clean)
		}
	}

	// Reject empty stub records
	isRich := out.ShortDescription != "" || out.DetailedDescription != "" || len(out.Genres) > 0 || len(out.Screenshots) > 0
	if out.AppID < 0 {
		isRich = isRich || out.HeaderImage != "" || out.CapsuleImage != ""
	}
	if !isRich {
		return nil, errors.New("metadata record lacks rich content")
	}
	return out, nil
}

// ValidateAndSanitizeP2PMapping checks and normalizes a title->AppID mapping received from a peer.
func ValidateAndSanitizeP2PMapping(in database.MetadataTitleMapping) (database.MetadataTitleMapping, bool) {
	if in.AppID == 0 {
		return database.MetadataTitleMapping{}, false
	}
	mp := database.MetadataTitleMapping{
		CanonicalKey: strings.ToLower(truncateRunes(stripControlChars(in.CanonicalKey), maxMappingFieldRunes)),
		SearchTitle:  truncateRunes(stripControlChars(in.SearchTitle), maxMappingFieldRunes),
		CleanTitle:   truncateRunes(stripControlChars(in.CleanTitle), maxMappingFieldRunes),
		AppID:        in.AppID,
	}
	if mp.CanonicalKey == "" && mp.CleanTitle != "" {
		mp.CanonicalKey = strings.ToLower(truncateRunes(remote.CleanCanonicalKey(mp.CleanTitle), maxMappingFieldRunes))
	}
	if mp.CanonicalKey == "" && mp.SearchTitle != "" {
		mp.CanonicalKey = strings.ToLower(truncateRunes(remote.CleanCanonicalKey(mp.SearchTitle), maxMappingFieldRunes))
	}
	if mp.CanonicalKey == "" {
		return database.MetadataTitleMapping{}, false
	}
	return mp, true
}

// ValidateAndSanitizeP2PReviews validates and strips control characters from a peer-provided reviews page.
func ValidateAndSanitizeP2PReviews(in *SteamReviewsResponse) (*SteamReviewsResponse, error) {
	if in == nil {
		return nil, errors.New("empty reviews response")
	}
	if len(in.Reviews) > maxReviewsPerPage {
		return nil, fmt.Errorf("too many reviews (%d)", len(in.Reviews))
	}
	if in.TotalReviews < 0 {
		return nil, errors.New("negative totalReviews")
	}
	out := &SteamReviewsResponse{
		Reviews:      make([]SteamAnonymizedReview, 0, len(in.Reviews)),
		Cursor:       truncateBytes(stripControlChars(in.Cursor), maxReviewCursorBytes),
		TotalReviews: in.TotalReviews,
		HasMore:      in.HasMore,
	}
	now := time.Now().Unix()
	for _, r := range in.Reviews {
		text := strings.TrimSpace(stripControlChars(r.Review))
		if text == "" {
			continue
		}
		text = truncateBytes(text, maxReviewTextBytes)
		ts := r.TimestampCreated
		if ts < 0 || ts > now+maxFutureSkewSeconds {
			ts = 0
		}
		votesUp := r.VotesUp
		if votesUp < 0 {
			votesUp = 0
		}
		votesFunny := r.VotesFunny
		if votesFunny < 0 {
			votesFunny = 0
		}
		out.Reviews = append(out.Reviews, SteamAnonymizedReview{
			ID:               truncateBytes(stripControlChars(r.ID), 64),
			VotedUp:          r.VotedUp,
			Review:           text,
			PlaytimeHours:    truncateBytes(stripControlChars(r.PlaytimeHours), 32),
			PlaytimeAtReview: truncateBytes(stripControlChars(r.PlaytimeAtReview), 32),
			VotesUp:          votesUp,
			VotesFunny:       votesFunny,
			TimestampCreated: ts,
			Language:         truncateBytes(strings.ToLower(stripControlChars(r.Language)), 32),
		})
	}
	if len(out.Reviews) == 0 && out.TotalReviews == 0 {
		return nil, errors.New("empty reviews page")
	}
	return out, nil
}

// FingerprintMetadata computes a canonical BLAKE3 hex digest of stable metadata fields for quorum matching.
func FingerprintMetadata(m *database.SteamMetadata) string {
	if m == nil {
		return ""
	}
	genres := make([]string, len(m.Genres))
	for i, g := range m.Genres {
		genres[i] = strings.ToLower(strings.TrimSpace(g))
	}
	sort.Strings(genres)
	payload := struct {
		AppID        int      `json:"appId"`
		Title        string   `json:"title"`
		HeaderImage  string   `json:"headerImage"`
		CapsuleImage string   `json:"capsuleImage"`
		ReleaseDate  string   `json:"releaseDate"`
		Genres       []string `json:"genres"`
		ShortDesc    string   `json:"shortDesc"`
	}{
		AppID:        m.AppID,
		Title:        strings.ToLower(strings.TrimSpace(m.Title)),
		HeaderImage:  m.HeaderImage,
		CapsuleImage: m.CapsuleImage,
		ReleaseDate:  strings.ToLower(strings.TrimSpace(m.ReleaseDate)),
		Genres:       genres,
		ShortDesc:    strings.TrimSpace(m.ShortDescription),
	}
	b, _ := json.Marshal(payload)
	sum := blake3.Sum256(b)
	return hex.EncodeToString(sum[:])
}

// FingerprintMapping computes a canonical BLAKE3 hex digest of a title->AppID mapping.
func FingerprintMapping(canonicalKey string, appID int) string {
	s := strings.ToLower(strings.TrimSpace(canonicalKey)) + "|" + strconv.Itoa(appID)
	sum := blake3.Sum256([]byte(s))
	return hex.EncodeToString(sum[:])
}

// FingerprintReviews computes a canonical BLAKE3 hex digest of a reviews page resilient to minor vote drift.
func FingerprintReviews(appID int, lang, cursor string, r *SteamReviewsResponse) string {
	if r == nil {
		return ""
	}
	ids := make([]string, 0, len(r.Reviews))
	for _, item := range r.Reviews {
		if item.ID != "" {
			vote := "0"
			if item.VotedUp {
				vote = "1"
			}
			ids = append(ids, item.ID+":"+vote)
		}
	}
	sort.Strings(ids)
	if len(ids) > 5 {
		ids = ids[:5]
	}
	raw := strconv.Itoa(appID) + "|" + strings.ToLower(strings.TrimSpace(lang)) + "|" + strings.TrimSpace(cursor) + "|" + strings.Join(ids, ",")
	sum := blake3.Sum256([]byte(raw))
	return hex.EncodeToString(sum[:])
}
