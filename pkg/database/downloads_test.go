package database

import (
	"testing"
)

func TestGetDownloadRecordByGameID_ReturnsAllColumns(t *testing.T) {
	db, err := InitDB(t.TempDir())
	if err != nil {
		t.Fatalf("InitDB failed: %v", err)
	}
	defer db.Close()

	want := DownloadRecord{
		ID:                    "dl-p2p-1",
		GameID:                42,
		GameTitle:             "Test Movie",
		RemotePath:            "/remote/movie.mkv",
		LocalPath:             `D:\Downloads\movie.mkv`,
		TotalBytes:            123456789,
		DownloadedBytes:       456789,
		Status:                "downloading",
		ErrorMessage:          "minor retry",
		IsTorrent:             false,
		MagnetURI:             "",
		IsDDL:                 true,
		DDLHost:               "PixelDrain",
		CurrentPart:           2,
		TotalParts:            5,
		IsP2P:                 true,
		IsDirectory:           true,
		CommunityRoomID:       "room-abc",
		CommunityShareID:      "share-xyz",
		CommunityManifestHash: "blake3-deadbeef",
		ContentCategory:       "movies",
		SelectedFilesJSON:     `["movie.mkv"]`,
	}
	if err := db.SaveDownloadRecord(want); err != nil {
		t.Fatalf("SaveDownloadRecord failed: %v", err)
	}

	got, err := db.GetDownloadRecordByGameID(42)
	if err != nil {
		t.Fatalf("GetDownloadRecordByGameID failed: %v", err)
	}
	if got == nil {
		t.Fatal("expected record, got nil")
	}
	if got.ID != want.ID ||
		got.IsDDL != want.IsDDL ||
		got.DDLHost != want.DDLHost ||
		got.CurrentPart != want.CurrentPart ||
		got.TotalParts != want.TotalParts ||
		got.IsP2P != want.IsP2P ||
		got.IsDirectory != want.IsDirectory ||
		got.CommunityRoomID != want.CommunityRoomID ||
		got.CommunityShareID != want.CommunityShareID ||
		got.CommunityManifestHash != want.CommunityManifestHash ||
		got.ContentCategory != want.ContentCategory ||
		got.SelectedFilesJSON != want.SelectedFilesJSON ||
		got.ErrorMessage != want.ErrorMessage {
		t.Fatalf("GetDownloadRecordByGameID lost fields:\ngot:  %+v\nwant: %+v", *got, want)
	}
}
