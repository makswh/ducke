package collections

import (
	"os"
	"testing"
)

func TestParseCompilationsCatalog(t *testing.T) {
	catalogPath := "C:/Users/user/.gemini/antigravity/brain/72b9b932-9e46-479a-9ca1-8c368dfac31f/.system_generated/steps/1822/content.md"
	content, err := os.ReadFile(catalogPath)
	if err != nil {
		t.Skipf("sample file not found, skipping: %v", err)
	}

	service := NewStopGameService(nil)
	resp := service.ParseCompilationsCatalog(string(content), "best", 1)

	if len(resp.Items) == 0 {
		t.Fatalf("expected compilations to be parsed, got 0")
	}

	t.Logf("Parsed %d compilations, total pages: %d", len(resp.Items), resp.TotalPages)

	first := resp.Items[0]
	if first.ID != "5439" {
		t.Errorf("expected ID '5439', got '%s'", first.ID)
	}
	if first.Title != "Все платины Василия Гальперова" {
		t.Errorf("expected Title 'Все платины Василия Гальперова', got '%s'", first.Title)
	}
	if first.GamesCount != 168 {
		t.Errorf("expected GamesCount 168, got %d", first.GamesCount)
	}
	if first.Rating != "+262" {
		t.Errorf("expected Rating '+262', got '%s'", first.Rating)
	}
	if first.AuthorName != "Василий Гальперов" {
		t.Errorf("expected AuthorName 'Василий Гальперов', got '%s'", first.AuthorName)
	}
	if len(first.PreviewImages) == 0 {
		t.Errorf("expected PreviewImages, got 0")
	}
}

func TestParseCompilationDetail(t *testing.T) {
	detailPath := "C:/Users/user/.gemini/antigravity/brain/72b9b932-9e46-479a-9ca1-8c368dfac31f/.system_generated/steps/1828/content.md"
	content, err := os.ReadFile(detailPath)
	if err != nil {
		t.Skipf("sample file not found, skipping: %v", err)
	}

	service := NewStopGameService(nil)
	detail := service.ParseCompilationDetail("4801", string(content))

	if detail.Title != "Культовые Инди" {
		t.Errorf("expected Title 'Культовые Инди', got '%s'", detail.Title)
	}
	if detail.GamesCount != 184 {
		t.Errorf("expected GamesCount 184, got %d", detail.GamesCount)
	}
	if detail.AuthorName != "Serdeshkin" {
		t.Errorf("expected AuthorName 'Serdeshkin', got '%s'", detail.AuthorName)
	}
	if len(detail.Games) == 0 {
		t.Fatalf("expected games to be parsed, got 0")
	}

	t.Logf("Parsed %d games on page 1 of compilation", len(detail.Games))

	firstGame := detail.Games[0]
	if firstGame.Title != "Zuma Deluxe" {
		t.Errorf("expected first game 'Zuma Deluxe', got '%s'", firstGame.Title)
	}
	if firstGame.StopGameScore != "4.0" {
		t.Errorf("expected first game score '4.0', got '%s'", firstGame.StopGameScore)
	}
	if firstGame.PosterURL == "" {
		t.Errorf("expected poster URL, got empty")
	}
}

func TestCleanCompilationTitle(t *testing.T) {
	tests := []struct {
		input    string
		expected string
	}{
		{"Все платины Василия Гальперова", "Все платины Василия Гальперова"},
		{"Культовые Инди", "Культовые Инди"},
		{"Лучшие игры 2024 года по версии StopGame", "Лучшие игры 2024 года"},
		{"«Наш выбор» StopGame", "«Наш выбор»"},
		{"StopGame: Главные релизы осени", "Главные релизы осени"},
		{"Подборка: Лучшие RPG", "Лучшие RPG"},
		{"Игры года — StopGame.ru", "Игры года"},
		{"Лучшие хорроры (StopGame)", "Лучшие хорроры"},
		{"От редакции: Топ стратегий", "Топ стратегий"},
	}

	for _, tc := range tests {
		actual := CleanCompilationTitle(tc.input)
		if actual != tc.expected {
			t.Errorf("CleanCompilationTitle(%q) = %q, expected %q", tc.input, actual, tc.expected)
		}
	}
}

func TestParseCompilationsResilientCSSHashes(t *testing.T) {
	catalogHTML := `
	<div data-key="9901">
		<article class="_card_x9z12 other-class">
			<picture class="_game-image_new88"><img src="https://stopgame.ru/img1.jpg" /></picture>
			<a href="/games/compilation/9901" class="_title_renamed99">Лучшие инди игры (по версии StopGame)</a>
			<span class="_content_v2">Подборка крутых игр</span>
			<span class="_rating-spinner__rating_abc">+42</span>
			<a class="_user-info_u1" href="/user/test"><span class="_user-info__name_n2">Автор</span></a>
			<a href="#sg-new/gamepad-1"><svg></svg> 25</a>
			<a href="#sg-new/comments-1"><svg></svg> 7</a>
		</article>
	</div>`

	service := NewStopGameService(nil)
	resp := service.ParseCompilationsCatalog(catalogHTML, "best", 1)
	if len(resp.Items) != 1 {
		t.Fatalf("expected 1 compilation item, got %d", len(resp.Items))
	}
	it := resp.Items[0]
	if it.ID != "9901" || it.Title != "Лучшие инди игры" || it.GamesCount != 25 || it.CommentsCount != 7 || it.Rating != "+42" {
		t.Fatalf("unexpected parsed compilation item: %+v", it)
	}

	detailHTML := `
	<h1 class="heading">Культовые игры <span class="_count_v9">(2)</span></h1>
	<div data-key="77">
		<a title="S.T.A.L.K.E.R. 2" href="/game/stalker_2" class="_card_any123">
			<img src="https://cdn.sg.ru/p1.jpg" class="_image_v3" />
			<button class="_rating_v4">4.5</button>
		</a>
	</div>`

	detail := service.ParseCompilationDetail("9901", detailHTML)
	if detail.Title != "Культовые игры" || detail.GamesCount != 2 || len(detail.Games) != 1 {
		t.Fatalf("unexpected compilation detail: %+v", detail)
	}
	if detail.Games[0].Title != "S.T.A.L.K.E.R. 2" || detail.Games[0].StopGameScore != "4.5" || detail.Games[0].PosterURL != "https://cdn.sg.ru/p1.jpg" {
		t.Fatalf("unexpected detail game: %+v", detail.Games[0])
	}
}
