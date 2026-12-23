package main

import (
	"context"
	"encoding/base64"
	"errors"
	"net/http"
	"os"
	"strings"
	"time"

	"gamevault/pkg/community"
	"gamevault/pkg/community/crypto"
	"gamevault/pkg/database"
	"gamevault/pkg/downloader"
	"gamevault/pkg/signalproto"

	wailsRuntime "github.com/wailsapp/wails/v2/pkg/runtime"
)

func (a *App) requireCommunity() (*community.CommunityService, error) {
	if a.community == nil {
		return nil, errors.New("сервис «Сообщество» не инициализирован")
	}
	return a.community, nil
}

// GetCommunityStatus returns signaling connection status, PeerID, nickname, and unread total.
func (a *App) GetCommunityStatus() community.CommunityStatus {
	if a.community == nil {
		return community.CommunityStatus{State: "disconnected"}
	}
	return a.community.GetStatus()
}

// UpdateCommunityProfile updates nickname and optional local avatar image.
func (a *App) UpdateCommunityProfile(nickname, avatarPath string) error {
	c, err := a.requireCommunity()
	if err != nil {
		return err
	}
	return c.UpdateProfile(nickname, avatarPath)
}

// ExportCommunityKey opens a save dialog and writes an Argon2id+XChaCha20-Poly1305 encrypted .ducke-key backup.
func (a *App) ExportCommunityKey(passphrase string) (string, error) {
	c, err := a.requireCommunity()
	if err != nil {
		return "", err
	}
	target, err := wailsRuntime.SaveFileDialog(a.ctx, wailsRuntime.SaveDialogOptions{
		Title:           "Экспорт ключа Ducke",
		DefaultFilename: "ducke-identity.ducke-key",
		Filters: []wailsRuntime.FileFilter{
			{DisplayName: "Ducke Key (*.ducke-key)", Pattern: "*.ducke-key"},
		},
	})
	if err != nil || target == "" {
		return "", err
	}
	data, err := crypto.ExportEncryptedBackup(c.Identity(), passphrase)
	if err != nil {
		return "", err
	}
	if err := os.WriteFile(target, data, 0600); err != nil {
		return "", err
	}
	return target, nil
}

// ImportCommunityKey opens a file dialog, decrypts a .ducke-key backup, and switches the active identity.
func (a *App) ImportCommunityKey(passphrase string) (string, error) {
	c, err := a.requireCommunity()
	if err != nil {
		return "", err
	}
	src, err := wailsRuntime.OpenFileDialog(a.ctx, wailsRuntime.OpenDialogOptions{
		Title: "Импорт ключа Ducke",
		Filters: []wailsRuntime.FileFilter{
			{DisplayName: "Ducke Key (*.ducke-key)", Pattern: "*.ducke-key"},
		},
	})
	if err != nil || src == "" {
		return "", err
	}
	data, err := os.ReadFile(src)
	if err != nil {
		return "", err
	}
	id, err := crypto.ImportEncryptedBackup(data, passphrase)
	if err != nil {
		return "", err
	}
	if err := c.ReplaceIdentity(id); err != nil {
		return "", err
	}
	return id.PeerID, nil
}

// TestSignalingServer verifies connectivity, Ed25519 auth, and latency of a signaling server URL.
func (a *App) TestSignalingServer(url string) community.SignalTestResult {
	if a.community == nil {
		return community.SignalTestResult{URL: url, Error: "Сервис не готов"}
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	return community.TestSignalingServer(ctx, a.community.Identity(), strings.TrimSpace(url))
}

// SelectImageFile opens a native file picker for images (avatars, covers, chat attachments).
func (a *App) SelectImageFile() (string, error) {
	return wailsRuntime.OpenFileDialog(a.ctx, wailsRuntime.OpenDialogOptions{
		Title: "Выберите изображение",
		Filters: []wailsRuntime.FileFilter{
			{DisplayName: "Images (*.png;*.jpg;*.jpeg;*.webp)", Pattern: "*.png;*.jpg;*.jpeg;*.webp"},
		},
	})
}

// GetCommunityRooms returns all joined community rooms.
func (a *App) GetCommunityRooms() ([]community.RoomSummaryDTO, error) {
	c, err := a.requireCommunity()
	if err != nil {
		return []community.RoomSummaryDTO{}, err
	}
	return c.GetRooms()
}

// CreateCommunityRoom creates a new room owned by this identity.
func (a *App) CreateCommunityRoom(req community.CreateRoomRequest) (*community.RoomSummaryDTO, error) {
	c, err := a.requireCommunity()
	if err != nil {
		return nil, err
	}
	return c.CreateRoom(req)
}

// JoinCommunityRoomByInvite joins a private or public room via ducke://room/... invite link.
func (a *App) JoinCommunityRoomByInvite(inviteCode string) (*community.RoomSummaryDTO, error) {
	c, err := a.requireCommunity()
	if err != nil {
		return nil, err
	}
	return c.JoinRoomByInvite(inviteCode)
}

// JoinPublicCommunityRoom joins a public room directly from the signaling directory.
func (a *App) JoinPublicCommunityRoom(card signalproto.PublicRoomCard, password string) (*community.RoomSummaryDTO, error) {
	c, err := a.requireCommunity()
	if err != nil {
		return nil, err
	}
	return c.JoinPublicRoom(card, password)
}

// LeaveCommunityRoom leaves and deletes local state for a room.
func (a *App) LeaveCommunityRoom(roomID string) error {
	c, err := a.requireCommunity()
	if err != nil {
		return err
	}
	return c.LeaveRoom(roomID)
}

// GetRoomInviteLink generates the ducke://room/... invite string for a room.
func (a *App) GetRoomInviteLink(roomID string) (string, error) {
	c, err := a.requireCommunity()
	if err != nil {
		return "", err
	}
	return c.GetRoomInviteLink(roomID)
}

// UpdateCommunityRoom updates title, description, tags, and public visibility (owner only).
func (a *App) UpdateCommunityRoom(roomID, title, description string, tags []string, isPublic bool) error {
	c, err := a.requireCommunity()
	if err != nil {
		return err
	}
	return c.UpdateRoomInfo(roomID, title, description, tags, isPublic)
}

// ListPublicCommunityRooms queries the active signaling server's ephemeral public directory.
func (a *App) ListPublicCommunityRooms(query, tag string) ([]signalproto.PublicRoomCard, error) {
	c, err := a.requireCommunity()
	if err != nil {
		return []signalproto.PublicRoomCard{}, err
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	return c.ListPublicRooms(ctx, query, tag)
}

// GetRoomMembers returns online members, roles, and NAT connection types.
func (a *App) GetRoomMembers(roomID string) ([]community.RoomMemberDTO, error) {
	c, err := a.requireCommunity()
	if err != nil {
		return []community.RoomMemberDTO{}, err
	}
	return c.GetRoomMembers(roomID)
}

// SetRoomModerator grants or revokes moderator rights (owner only).
func (a *App) SetRoomModerator(roomID, peerID string, isMod bool) error {
	c, err := a.requireCommunity()
	if err != nil {
		return err
	}
	return c.SetRoomModerator(roomID, peerID, isMod)
}

// BanRoomPeer bans a member and rotates the room's encryption key epoch.
func (a *App) BanRoomPeer(roomID, peerID string) error {
	c, err := a.requireCommunity()
	if err != nil {
		return err
	}
	return c.BanRoomPeer(roomID, peerID)
}

// UnbanRoomPeer removes a peer from the room's banned list (owner or moderator).
func (a *App) UnbanRoomPeer(roomID, peerID string) error {
	c, err := a.requireCommunity()
	if err != nil {
		return err
	}
	return c.UnbanRoomPeer(roomID, peerID)
}

// RotateCommunityRoomKey generates a new encryption key epoch and distributes it pairwise (owner only).
func (a *App) RotateCommunityRoomKey(roomID string) error {
	c, err := a.requireCommunity()
	if err != nil {
		return err
	}
	return c.RotateRoomKey(roomID)
}

// GetRoomBannedPeers returns the room's banned peer list enriched with cached profiles.
func (a *App) GetRoomBannedPeers(roomID string) ([]community.BannedPeerDTO, error) {
	c, err := a.requireCommunity()
	if err != nil {
		return []community.BannedPeerDTO{}, err
	}
	return c.GetBannedPeers(roomID)
}

// DeleteRoomMessage deletes a message locally and broadcasts a signed deletion tombstone.
func (a *App) DeleteRoomMessage(roomID, msgID string) error {
	c, err := a.requireCommunity()
	if err != nil {
		return err
	}
	return c.DeleteRoomMessage(roomID, msgID)
}

// GetRoomMessages returns chronological paginated room messages.
func (a *App) GetRoomMessages(roomID string, beforeTs int64, limit int) ([]database.CommunityMessageRecord, error) {
	return a.db.GetCommunityMessages(roomID, beforeTs, limit)
}

// SendRoomMessage sends an E2EE text message to a room.
func (a *App) SendRoomMessage(roomID, body, replyToMsgID string) (database.CommunityMessageRecord, error) {
	c, err := a.requireCommunity()
	if err != nil {
		return database.CommunityMessageRecord{}, err
	}
	return c.SendRoomMessage(roomID, "text", body, replyToMsgID, "")
}

// SendRoomImage sends an E2EE image attachment (≤ 4 MiB) to a room.
func (a *App) SendRoomImage(roomID, imagePath, caption string) (database.CommunityMessageRecord, error) {
	c, err := a.requireCommunity()
	if err != nil {
		return database.CommunityMessageRecord{}, err
	}
	return c.SendRoomImage(roomID, imagePath, caption)
}

// MarkRoomRead clears unread message counters for a room.
func (a *App) MarkRoomRead(roomID string) error {
	err := a.db.UpdateCommunityRoomUnread(roomID, 0, time.Now().Unix())
	if err == nil && a.community != nil {
		a.emitEvent("community:state", a.community.GetStatus())
	}
	return err
}

// GetDMConversations returns all DM conversation threads.
func (a *App) GetDMConversations() ([]database.CommunityDMConversation, error) {
	return a.db.GetCommunityDMConversations()
}

// GetDMMessages returns chronological paginated direct messages with peerID.
func (a *App) GetDMMessages(peerID string, beforeTs int64, limit int) ([]database.CommunityDMRecord, error) {
	_ = a.db.MarkDMRead(peerID)
	return a.db.GetCommunityDMs(peerID, beforeTs, limit)
}

// SendDirectMessage sends an E2EE direct message (queued in outbox if peer is offline).
func (a *App) SendDirectMessage(peerID, body, replyToMsgID string) (database.CommunityDMRecord, error) {
	c, err := a.requireCommunity()
	if err != nil {
		return database.CommunityDMRecord{}, err
	}
	return c.SendDirectMessage(peerID, "text", body, replyToMsgID, "")
}

// SendDirectImage sends an E2EE image attachment in a DM.
func (a *App) SendDirectImage(peerID, imagePath, caption string) (database.CommunityDMRecord, error) {
	c, err := a.requireCommunity()
	if err != nil {
		return database.CommunityDMRecord{}, err
	}
	return c.SendDirectImage(peerID, imagePath, caption)
}

// GetCommunityMediaDataURL fetches a cached (or peer-supplied) E2EE media blob as a data URL.
func (a *App) GetCommunityMediaDataURL(hash string) (string, error) {
	c, err := a.requireCommunity()
	if err != nil {
		return "", err
	}
	data, err := c.FetchMedia(hash, 8*time.Second)
	if err != nil {
		return "", err
	}
	mime := http.DetectContentType(data)
	return "data:" + mime + ";base64," + base64.StdEncoding.EncodeToString(data), nil
}

// GetRoomShares returns all shared game folders in a room.
func (a *App) GetRoomShares(roomID string) ([]community.ShareDTO, error) {
	c, err := a.requireCommunity()
	if err != nil {
		return []community.ShareDTO{}, err
	}
	return c.GetRoomShares(roomID)
}

// CreateSharedFolder indexes a local directory with BLAKE3 and publishes it to the room.
func (a *App) CreateSharedFolder(req community.CreateShareRequest) (*community.ShareDTO, error) {
	c, err := a.requireCommunity()
	if err != nil {
		return nil, err
	}
	baseCtx := a.ctx
	if baseCtx == nil {
		baseCtx = context.Background()
	}
	return c.IndexAndPublishFolder(baseCtx, req)
}

// StartSharedFolderIndex launches folder BLAKE3 hashing in the background and returns the task descriptor immediately.
func (a *App) StartSharedFolderIndex(req community.CreateShareRequest) (community.IndexTaskDTO, error) {
	c, err := a.requireCommunity()
	if err != nil {
		return community.IndexTaskDTO{}, err
	}
	return c.StartIndexAndPublishFolder(req)
}

// GetCommunityIndexTasks lists active and recent folder-hashing tasks for a room.
func (a *App) GetCommunityIndexTasks(roomID string) []community.IndexTaskDTO {
	if a.community == nil {
		return []community.IndexTaskDTO{}
	}
	return a.community.GetIndexTasks(roomID)
}

// CancelCommunityIndexTask cancels an active folder-hashing task.
func (a *App) CancelCommunityIndexTask(taskID string) error {
	c, err := a.requireCommunity()
	if err != nil {
		return err
	}
	return c.CancelIndexTask(taskID)
}

// ClearCommunityIndexTasks clears finished, cancelled, and failed hashing tasks for a room.
func (a *App) ClearCommunityIndexTasks(roomID string) {
	if a.community != nil {
		a.community.ClearFinishedIndexTasks(roomID)
	}
}

// GetRoomUploadActivity lists peers currently downloading (or recently downloaded) locally seeded shares in a room.
func (a *App) GetRoomUploadActivity(roomID string) []community.UploadSessionDTO {
	if a.community == nil {
		return []community.UploadSessionDTO{}
	}
	return a.community.GetRoomUploads(roomID)
}

// ClearRoomUploadActivity removes inactive outgoing upload entries for a room.
func (a *App) ClearRoomUploadActivity(roomID string) {
	if a.community != nil {
		a.community.ClearInactiveUploads(roomID)
	}
}

// UpdateSharedFolder edits metadata of an owned shared folder.
func (a *App) UpdateSharedFolder(req community.UpdateShareRequest) (*community.ShareDTO, error) {
	c, err := a.requireCommunity()
	if err != nil {
		return nil, err
	}
	return c.UpdateSharedFolder(req)
}

// DeleteSharedFolder removes a shared folder entry locally (and broadcasts signed deletion to the room if owner/moderator).
func (a *App) DeleteSharedFolder(roomID, shareID string) error {
	if a.community != nil {
		return a.community.DeleteSharedFolder(roomID, shareID)
	}
	err := a.db.DeleteCommunityShare(shareID)
	if err == nil {
		a.emitEvent("community:shares:updated", roomID)
	}
	return err
}

// ToggleShareSeeding enables or disables seeding for a locally available shared folder.
func (a *App) ToggleShareSeeding(shareID string, enabled bool) error {
	if a.community != nil {
		return a.community.SetShareSeeding(shareID, enabled)
	}
	rec, err := a.db.GetCommunityShare(shareID)
	if err != nil || rec == nil {
		return errors.New("раздача не найдена")
	}
	if err := a.db.SetShareSeeding(shareID, enabled, ""); err != nil {
		return err
	}
	a.emitEvent("community:shares:updated", rec.RoomID)
	return nil
}

// FetchShareManifestDetails fetches the verified full file list from online seeders.
func (a *App) FetchShareManifestDetails(roomID, shareID string) (*community.SharedFolderManifest, error) {
	c, err := a.requireCommunity()
	if err != nil {
		return nil, err
	}
	ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
	defer cancel()
	return c.FetchFullManifest(ctx, roomID, shareID)
}

// StartCommunityShareDownload enqueues a community shared folder inside DownloadManager.
func (a *App) StartCommunityShareDownload(roomID, shareID, destPath string) (string, error) {
	rec, err := a.db.GetCommunityShare(shareID)
	if err != nil || rec == nil {
		return "", errors.New("раздача не найдена")
	}
	cover := ""
	if rec.SteamAppID > 0 {
		if meta, err := a.db.GetSteamMetadataFromCache(rec.SteamAppID); err == nil && meta != nil {
			cover = meta.HeaderImage
			if cover == "" {
				cover = meta.CapsuleImage
			}
		}
	}
	return a.downloader.StartP2PDownload(downloader.P2PDownloadRequest{
		RoomID:       roomID,
		ShareID:      shareID,
		ManifestHash: rec.ManifestHash,
		Title:        rec.Title,
		CoverImage:   cover,
		TotalBytes:   rec.TotalBytes,
		FileCount:    rec.FileCount,
		DestDir:      destPath,
	})
}

// SearchSteamForShare searches Steam Store games for linking a shared folder's metadata.
func (a *App) SearchSteamForShare(query string) ([]map[string]any, error) {
	if a.steamService == nil || strings.TrimSpace(query) == "" {
		return []map[string]any{}, nil
	}
	cands, err := a.steamService.SearchSteamCandidatesWithPriority(strings.TrimSpace(query), true)
	if err != nil || len(cands) == 0 {
		return []map[string]any{}, nil
	}
	limit := len(cands)
	if limit > 8 {
		limit = 8
	}
	out := make([]map[string]any, 0, limit)
	for _, c := range cands[:limit] {
		out = append(out, map[string]any{
			"appId":        c.AppID,
			"title":        c.Name,
			"capsuleImage": "https://cdn.akamai.steamstatic.com/steam/apps/" + strconvI(c.AppID) + "/library_600x900.jpg",
			"headerImage":  "https://cdn.akamai.steamstatic.com/steam/apps/" + strconvI(c.AppID) + "/header.jpg",
		})
	}
	return out, nil
}

// ShowCommunityNotification displays a rate-limited native OS notification (Windows Toast / Linux D-Bus).
func (a *App) ShowCommunityNotification(title, body string) error {
	if a.notifier == nil {
		return nil
	}
	a.notifier.SendAsync(title, body)
	return nil
}

// TestCommunityNotification immediately triggers a native OS test notification.
func (a *App) TestCommunityNotification() error {
	if a.notifier == nil {
		return errors.New("уведомления не инициализированы")
	}
	return a.notifier.SendImmediate("Ducke · Сообщество", "Системные уведомления работают.")
}

func strconvI(v int) string {
	if v <= 0 {
		return "0"
	}
	var buf [20]byte
	i := len(buf)
	for v > 0 {
		i--
		buf[i] = byte('0' + v%10)
		v /= 10
	}
	return string(buf[i:])
}
