package community

import "testing"

func TestDetectRoomMention(t *testing.T) {
	tests := []struct {
		name        string
		body        string
		nick        string
		replySender string
		myPeerID    string
		want        bool
	}{
		{"exact latin nick", "Привет, @Alice как дела?", "alice", "", "me", true},
		{"nick at start", "@mkwh посмотри", "mkwh", "", "me", true},
		{"nick at end with punct", "Заходи в игру, @mkwh!", "mkwh", "", "me", true},
		{"cyrillic nick case insensitive", "эй (@Максим) го", "максим", "", "me", true},
		{"nick prefix does not match longer word", "привет @mkwh2", "mkwh", "", "me", false},
		{"email does not trigger mention", "пиши на user@mkwh.com", "mkwh", "", "me", false},
		{"mention all", "Ребята @all, обновил раздачу", "mkwh", "", "me", true},
		{"mention everyone", "@Everyone сбор", "mkwh", "", "me", true},
		{"mention vse", "всем привет @все!", "mkwh", "", "me", true},
		{"reply to own message", "согласен", "mkwh", "me", "me", true},
		{"reply to someone else", "согласен", "mkwh", "other", "me", false},
		{"ordinary message", "кто сегодня в кооп?", "mkwh", "", "me", false},
		{"empty nick still matches all", "@all проверка", "", "", "me", true},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got := detectRoomMention(tc.body, tc.nick, tc.replySender, tc.myPeerID)
			if got != tc.want {
				t.Errorf("detectRoomMention(%q, %q, %q, %q) = %v; want %v",
					tc.body, tc.nick, tc.replySender, tc.myPeerID, got, tc.want)
			}
		})
	}
}
