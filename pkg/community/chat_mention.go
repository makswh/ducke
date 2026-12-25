package community

import (
	"strings"
	"unicode"
)

func isMentionBeforeBoundary(r rune) bool {
	return unicode.IsSpace(r) || strings.ContainsRune("([,.:;!?-", r)
}

func isMentionAfterBoundary(r rune) bool {
	return unicode.IsSpace(r) || strings.ContainsRune(")],.:;!?-", r)
}

// detectRoomMention reports whether an incoming room message mentions the current user
// via @<nickname>, @all/@everyone/@все, or by directly replying to the user's own message.
func detectRoomMention(body, myNickname, replyToSenderPeerID, myPeerID string) bool {
	if replyToSenderPeerID != "" && myPeerID != "" && replyToSenderPeerID == myPeerID {
		return true
	}
	if body == "" || !strings.ContainsRune(body, '@') {
		return false
	}

	lowerBody := []rune(strings.ToLower(body))
	targets := []string{"all", "everyone", "все"}
	nick := strings.TrimSpace(strings.ToLower(myNickname))
	if nick != "" {
		targets = append(targets, nick)
	}

	for i := 0; i < len(lowerBody); i++ {
		if lowerBody[i] != '@' {
			continue
		}
		if i > 0 && !isMentionBeforeBoundary(lowerBody[i-1]) {
			continue
		}
		rest := lowerBody[i+1:]
		for _, target := range targets {
			tr := []rune(target)
			if len(rest) < len(tr) {
				continue
			}
			matched := true
			for j := 0; j < len(tr); j++ {
				if rest[j] != tr[j] {
					matched = false
					break
				}
			}
			if !matched {
				continue
			}
			if len(rest) == len(tr) || isMentionAfterBoundary(rest[len(tr)]) {
				return true
			}
		}
	}
	return false
}
