package main

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"gamevault/pkg/community"

	"gamevault/pkg/database"
	"gamevault/pkg/downloader"
	"gamevault/pkg/signalproto"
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
	target, err := a.saveFileDialog(
		"Экспорт ключа Ducke",
		"ducke-identity.ducke-key",
		fileFilter{DisplayName: "Ducke Key (*.ducke-key)", Pattern: "*.ducke-key"},
	)
	if err != nil || target == "" {
		return "", err
	}
	data, err := c.ExportQualityProfile(passphrase)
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
	src, err := a.openFileDialog(
		"Импорт ключа Ducke",
		"",
		fileFilter{DisplayName: "Ducke Key (*.ducke-key)", Pattern: "*.ducke-key"},
	)
	if err != nil || src == "" {
		return "", err
	}
	data, err := community.ReadFileBounded(src, 128<<20)
	if err != nil {
		return "", err
	}
	return c.ImportQualityProfile(data, passphrase)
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
	return a.openFileDialog(
		"Выберите изображение",
		"",
		fileFilter{DisplayName: "Images (*.png;*.jpg;*.jpeg;*.webp)", Pattern: "*.png;*.jpg;*.jpeg;*.webp"},
	)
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

// LeaveCommunityRoom leaves and deletes local state for a room (non-owners only).
func (a *App) LeaveCommunityRoom(roomID string) error {
	c, err := a.requireCommunity()
	if err != nil {
		return err
	}
	return c.LeaveRoom(roomID)
}

// CheckRoomLeaveStatus reports whether the current user can leave, delete, or must transfer ownership first.
func (a *App) CheckRoomLeaveStatus(roomID string) (*community.RoomLeaveCheckDTO, error) {
	c, err := a.requireCommunity()
	if err != nil {
		return nil, err
	}
	return c.CheckRoomLeaveStatus(roomID)
}

// OfferRoomOwnership sends a signed two-step ownership transfer offer (owner only).
func (a *App) OfferRoomOwnership(roomID, targetPeerID string) error {
	c, err := a.requireCommunity()
	if err != nil {
		return err
	}
	return c.OfferRoomOwnership(roomID, targetPeerID)
}

// CancelRoomOwnershipOffer revokes a pending ownership transfer offer (owner only).
func (a *App) CancelRoomOwnershipOffer(roomID string) error {
	c, err := a.requireCommunity()
	if err != nil {
		return err
	}
	return c.CancelRoomOwnershipOffer(roomID)
}

// AcceptRoomOwnership accepts a pending ownership transfer offer addressed to the current user.
func (a *App) AcceptRoomOwnership(roomID string) error {
	c, err := a.requireCommunity()
	if err != nil {
		return err
	}
	return c.AcceptRoomOwnership(roomID)
}

// DeclineRoomOwnership declines a pending ownership transfer offer addressed to the current user.
func (a *App) DeclineRoomOwnership(roomID string) error {
	c, err := a.requireCommunity()
	if err != nil {
		return err
	}
	return c.DeclineRoomOwnership(roomID)
}

// DeleteEmptyCommunityRoom deletes an empty room (owner only, exact title confirmation required).
func (a *App) DeleteEmptyCommunityRoom(roomID, confirmTitle string) error {
	c, err := a.requireCommunity()
	if err != nil {
		return err
	}
	return c.DeleteEmptyRoom(roomID, confirmTitle)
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

// GetCommunityMediaDataURL fetches a cached (or peer-supplied) E2EE media blob as a validated image data URL.
func (a *App) GetCommunityMediaDataURL(hash string) (string, error) {
	return a.GetCommunityMediaDataURLScoped(hash, "", "")
}

// GetCommunityMediaDataURLScoped fetches an image strictly from peers authorized for the given scope
// ("dm" -> only targetID, "room" -> only room members) and enforces safe raster MIME validation.
func (a *App) GetCommunityMediaDataURLScoped(hash, scope, targetID string) (string, error) {
	c, err := a.requireCommunity()
	if err != nil {
		return "", err
	}
	data, err := c.FetchMediaScoped(hash, scope, targetID, 8*time.Second)
	if err != nil {
		return "", err
	}
	mime, err := community.ValidateSafeImageBytes(data)
	if err != nil {
		return "", err
	}
	return "data:" + mime + ";base64," + base64.StdEncoding.EncodeToString(data), nil
}

// SelectChatFile opens a native file picker for sending any file directly in a chat or DM.
func (a *App) SelectChatFile() (string, error) {
	return a.openFileDialog(
		"Выберите файл для отправки",
		"",
		fileFilter{DisplayName: "Все файлы (*.*)", Pattern: "*.*"},
	)
}

// InspectChatFile runs filename sanitization, extension risk classification, and magic-byte anti-spoofing checks.
func (a *App) InspectChatFile(filePath string) (community.FileInspection, error) {
	c, err := a.requireCommunity()
	if err != nil {
		return community.FileInspection{}, err
	}
	return c.InspectChatFile(filePath)
}

// SendRoomFile validates, indexes, seeds directly from disk, and broadcasts a file message to a room.
func (a *App) SendRoomFile(roomID, filePath, caption, replyToMsgID string) (database.CommunityMessageRecord, error) {
	c, err := a.requireCommunity()
	if err != nil {
		return database.CommunityMessageRecord{}, err
	}
	baseCtx := a.ctx
	if baseCtx == nil {
		baseCtx = context.Background()
	}
	return c.SendRoomFile(baseCtx, roomID, filePath, caption, replyToMsgID)
}

// SendDirectFile validates, indexes, seeds strictly for peerID, and sends a file message in a DM.
func (a *App) SendDirectFile(peerID, filePath, caption, replyToMsgID string) (database.CommunityDMRecord, error) {
	c, err := a.requireCommunity()
	if err != nil {
		return database.CommunityDMRecord{}, err
	}
	baseCtx := a.ctx
	if baseCtx == nil {
		baseCtx = context.Background()
	}
	return c.SendDirectFile(baseCtx, peerID, filePath, caption, replyToMsgID)
}

// GetChatFileStatuses returns local existence, independent risk classification, and online seeder counts.
func (a *App) GetChatFileStatuses(fileIDs []string) (map[string]community.ChatFileStatusDTO, error) {
	c, err := a.requireCommunity()
	if err != nil {
		return map[string]community.ChatFileStatusDTO{}, err
	}
	return c.GetChatFileStatuses(fileIDs), nil
}

// StartChatFileDownload validates file safety, prompts "Save As..." with a sanitized filename,
// and enqueues a P2P Swarm download integrated with the unified Downloads manager.
func (a *App) StartChatFileDownload(fileID string) (string, error) {
	c, err := a.requireCommunity()
	if err != nil {
		return "", err
	}
	if a.downloader == nil {
		return "", errors.New("менеджер загрузок не инициализирован")
	}
	rec, err := c.EnsureChatFileRecord(fileID)
	if err != nil || rec == nil {
		return "", errors.New("файл не найден")
	}
	safeName, _, risk, reason := community.ClassifyChatFilename(rec.FileName)
	if risk == community.FileRiskBlocked {
		return "", errors.New(reason)
	}
	target, err := a.saveFileDialog("Сохранить файл", safeName)
	if err != nil || target == "" {
		return "", err
	}
	return a.downloader.StartP2PChatFileDownload(downloader.P2PChatFileDownloadRequest{
		FileID:       rec.FileID,
		RoomID:       rec.RoomID,
		ManifestHash: rec.ManifestHash,
		FileName:     safeName,
		TotalBytes:   rec.TotalBytes,
		DestFilePath: target,
	})
}

// RevealChatFileInFolder highlights a saved chat file in the OS file manager without executing it.
func (a *App) RevealChatFileInFolder(filePath string) error {
	clean := filepath.Clean(strings.TrimSpace(filePath))
	if clean == "" {
		return errors.New("путь к файлу пуст")
	}
	info, err := os.Stat(clean)
	if err != nil {
		return errors.New("файл не найден на диске")
	}
	if runtime.GOOS == "windows" {
		if info.IsDir() {
			return exec.Command("explorer", clean).Start()
		}
		return exec.Command("explorer", "/select,"+clean).Start()
	}
	dir := clean
	if !info.IsDir() {
		dir = filepath.Dir(clean)
	}
	return exec.Command("xdg-open", dir).Start()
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

// StartCommunityVideoStream starts or reuses a progressive P2P download and returns a loopback HTTP Range stream URL.
func (a *App) StartCommunityVideoStream(roomID, shareID, relPath string) (*community.StreamSessionDTO, error) {
	c, err := a.requireCommunity()
	if err != nil {
		return nil, err
	}
	rec, err := a.db.GetCommunityShare(shareID)
	if err != nil || rec == nil || rec.RoomID != roomID {
		return nil, errors.New("раздача не найдена")
	}

	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	var downloadID string
	fallbackLocalDir := ""
	localReady := false
	if rec.LocalPath != "" {
		if info, statErr := os.Stat(rec.LocalPath); statErr == nil && info.IsDir() {
			localReady = true
			if strings.TrimSpace(relPath) != "" {
				if cleanRel, relErr := community.SanitizeShareRelPath(relPath); relErr == nil {
					if _, fErr := os.Stat(filepath.Join(rec.LocalPath, filepath.FromSlash(cleanRel))); fErr != nil {
						localReady = false
					}
				}
			}
		}
	}
	if !localReady {
		existingJob := c.TransferEngine().ActiveJob(rec.ManifestHash)
		hasDiskJob := existingJob != nil && !existingJob.IsStreamOnly()
		if hasDiskJob && a.cfgManager != nil {
			dlRoot := a.cfgManager.GetSettings().DownloadPath
			if dlRoot != "" {
				fallbackLocalDir = filepath.Join(dlRoot, downloader.SanitizeFilename(rec.Title))
			}
		}
	}
	return c.StartVideoStream(ctx, roomID, shareID, relPath, downloadID, fallbackLocalDir)
}

// StopCommunityVideoStream closes a loopback HTTP streaming session without interrupting the background download.
func (a *App) StopCommunityVideoStream(token string) {
	if a.community != nil {
		a.community.StopVideoStream(token)
	}
}

// GetExternalVideoPlayers returns installed external video players (plus any user-configured path) and the OS default handler.
func (a *App) GetExternalVideoPlayers() []community.ExternalPlayerDTO {
	customPath := ""
	if a.cfgManager != nil {
		customPath = a.cfgManager.GetSettings().Community.CustomVideoPlayerPath
	}
	return community.DetectExternalVideoPlayersWithCustom(customPath)
}

// SelectExternalVideoPlayer opens a native file picker to choose a custom external video player executable.
func (a *App) SelectExternalVideoPlayer() (string, error) {
	if runtime.GOOS == "windows" {
		return a.openFileDialog(
			"Выберите видеоплеер",
			"",
			fileFilter{DisplayName: "Исполняемые файлы (*.exe)", Pattern: "*.exe"},
		)
	}
	return a.openFileDialog(
		"Выберите видеоплеер",
		"",
		fileFilter{DisplayName: "Все файлы (*)", Pattern: "*"},
	)
}

// OpenStreamInExternalPlayer launches a local loopback stream URL in the selected external video player.
func (a *App) OpenStreamInExternalPlayer(playerID, streamURL, title string) error {
	customPath := ""
	if a.cfgManager != nil {
		customPath = a.cfgManager.GetSettings().Community.CustomVideoPlayerPath
	}
	return community.OpenInExternalPlayerWithCustom(playerID, streamURL, title, customPath)
}

// StartCommunityShareDownload enqueues a community shared folder inside DownloadManager.
func (a *App) StartCommunityShareDownload(roomID, shareID, destPath string) (string, error) {
	return a.StartCommunityShareDownloadSelected(roomID, shareID, destPath, nil)
}

// StartCommunityShareDownloadSelected enqueues a full or selective community shared-folder download inside DownloadManager.
func (a *App) StartCommunityShareDownloadSelected(roomID, shareID, destPath string, selectedFiles []string) (string, error) {
	rec, err := a.db.GetCommunityShare(shareID)
	if err != nil || rec == nil || rec.RoomID != roomID {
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
	var manifest community.SharedFolderManifest
	_ = json.Unmarshal([]byte(rec.ManifestJSON), &manifest)
	contentCategory := community.InferShareCategory(manifest.Category, rec.SteamAppID, rec.Tags, manifest.Files)
	return a.downloader.StartP2PDownload(downloader.P2PDownloadRequest{
		RoomID:          roomID,
		ShareID:         shareID,
		ManifestHash:    rec.ManifestHash,
		Title:           rec.Title,
		CoverImage:      cover,
		ContentCategory: contentCategory,
		TotalBytes:      rec.TotalBytes,
		FileCount:       rec.FileCount,
		DestDir:         destPath,
		SelectedFiles:   selectedFiles,
	})
}

// CheckCommunityShareChanges checks whether an owned share's local folder has added, removed, or resized files.
func (a *App) CheckCommunityShareChanges(shareID string) (*community.ShareFolderDiffDTO, error) {
	c, err := a.requireCommunity()
	if err != nil {
		return nil, err
	}
	return c.CheckShareLocalChanges(shareID)
}

// ReindexSharedFolder starts a background re-indexing job for an owned share while preserving its ShareID and metadata.
func (a *App) ReindexSharedFolder(roomID, shareID string, postInChat bool) (community.IndexTaskDTO, error) {
	c, err := a.requireCommunity()
	if err != nil {
		return community.IndexTaskDTO{}, err
	}
	return c.ReindexSharedFolder(roomID, shareID, postInChat)
}

// ReconnectCommunityPeer triggers a fresh WebRTC handshake/ICE negotiation with peerID.
func (a *App) ReconnectCommunityPeer(peerID string) error {
	c, err := a.requireCommunity()
	if err != nil {
		return err
	}
	return c.ReconnectPeer(peerID)
}

// ReconnectRelayedRoomPeers restarts P2P links for all peers currently routed via TURN relay in roomID.
func (a *App) ReconnectRelayedRoomPeers(roomID string) (int, error) {
	c, err := a.requireCommunity()
	if err != nil {
		return 0, err
	}
	return c.ReconnectRelayedRoomPeers(roomID)
}

// GetCommunityNetworkDiagnostics reports VPN/TUN adapter hints and direct vs relayed peer counts.
func (a *App) GetCommunityNetworkDiagnostics() community.NetworkDiagnosticsDTO {
	if a.community == nil {
		return community.NetworkDiagnosticsDTO{VPNAdapters: []string{}}
	}
	return a.community.DiagnoseNetwork()
}

// SetRoomNotifyMode updates the per-room notification preference ("default" | "all" | "mentions" | "muted").
func (a *App) SetRoomNotifyMode(roomID, mode string) error {
	c, err := a.requireCommunity()
	if err != nil {
		return err
	}
	return c.SetRoomNotifyMode(roomID, mode)
}

// SearchRoomMessages performs Cyrillic-safe keyword search inside a room's chat history.
func (a *App) SearchRoomMessages(roomID, query string, limit int) ([]database.CommunityMessageRecord, error) {
	c, err := a.requireCommunity()
	if err != nil {
		return []database.CommunityMessageRecord{}, err
	}
	return c.SearchRoomMessages(roomID, query, limit)
}

// SearchDMMessages performs Cyrillic-safe keyword search inside a DM thread.
func (a *App) SearchDMMessages(peerID, query string, limit int) ([]database.CommunityDMRecord, error) {
	c, err := a.requireCommunity()
	if err != nil {
		return []database.CommunityDMRecord{}, err
	}
	return c.SearchDMMessages(peerID, query, limit)
}

// GetRoomMessagesAround returns a chronological slice of room messages centered around targetTs.
func (a *App) GetRoomMessagesAround(roomID string, targetTs int64) ([]database.CommunityMessageRecord, error) {
	c, err := a.requireCommunity()
	if err != nil {
		return []database.CommunityMessageRecord{}, err
	}
	return c.GetRoomMessagesAround(roomID, targetTs)
}

// GetDMMessagesAround returns a chronological slice of DM messages centered around targetTs.
func (a *App) GetDMMessagesAround(peerID string, targetTs int64) ([]database.CommunityDMRecord, error) {
	c, err := a.requireCommunity()
	if err != nil {
		return []database.CommunityDMRecord{}, err
	}
	return c.GetDMMessagesAround(peerID, targetTs)
}

// GetRoomChatMedia returns image/file attachments shared inside a room chat.
func (a *App) GetRoomChatMedia(roomID, kind string, limit int) ([]database.CommunityMessageRecord, error) {
	c, err := a.requireCommunity()
	if err != nil {
		return []database.CommunityMessageRecord{}, err
	}
	return c.GetRoomChatMedia(roomID, kind, limit)
}

// GetDMChatMedia returns image/file attachments shared inside a DM thread.
func (a *App) GetDMChatMedia(peerID, kind string, limit int) ([]database.CommunityDMRecord, error) {
	c, err := a.requireCommunity()
	if err != nil {
		return []database.CommunityDMRecord{}, err
	}
	return c.GetDMChatMedia(peerID, kind, limit)
}

// EditRoomMessage edits an own room message and broadcasts an encrypted edit envelope.
func (a *App) EditRoomMessage(roomID, msgID, newBody string) (database.CommunityMessageRecord, error) {
	c, err := a.requireCommunity()
	if err != nil {
		return database.CommunityMessageRecord{}, err
	}
	return c.EditRoomMessage(roomID, msgID, newBody)
}

// EditDirectMessage edits an outgoing DM message and notifies the peer if online.
func (a *App) EditDirectMessage(peerID, msgID, newBody string) (database.CommunityDMRecord, error) {
	c, err := a.requireCommunity()
	if err != nil {
		return database.CommunityDMRecord{}, err
	}
	return c.EditDirectMessage(peerID, msgID, newBody)
}

// SetRoomMessagePinned pins or unpins a room message (owner/moderator only).
func (a *App) SetRoomMessagePinned(roomID, msgID string, pinned bool) error {
	c, err := a.requireCommunity()
	if err != nil {
		return err
	}
	return c.SetRoomMessagePinned(roomID, msgID, pinned)
}

// GetRoomPinnedMessages returns active pinned messages for a room.
func (a *App) GetRoomPinnedMessages(roomID string) ([]community.PinnedMessageDTO, error) {
	c, err := a.requireCommunity()
	if err != nil {
		return []community.PinnedMessageDTO{}, err
	}
	return c.GetRoomPinnedMessages(roomID)
}

// SetCommunityPeerBlocked blocks or unblocks a peer locally for direct messages.
func (a *App) SetCommunityPeerBlocked(peerID string, blocked bool) error {
	c, err := a.requireCommunity()
	if err != nil {
		return err
	}
	return c.SetPeerBlocked(peerID, blocked)
}

// GetBlockedCommunityPeers returns locally blocked peers.
func (a *App) GetBlockedCommunityPeers() ([]community.BannedPeerDTO, error) {
	c, err := a.requireCommunity()
	if err != nil {
		return []community.BannedPeerDTO{}, err
	}
	return c.GetBlockedPeers()
}

// DeleteDMConversation deletes local DM history with peerID and stops seeding DM-scoped files.
func (a *App) DeleteDMConversation(peerID string) error {
	c, err := a.requireCommunity()
	if err != nil {
		return err
	}
	return c.DeleteDMConversation(peerID)
}

// InspectShareFolder inspects a local folder to suggest category, title, cover, and metadata hints.
func (a *App) InspectShareFolder(localPath string) (*community.FolderInspectionDTO, error) {
	return community.InspectShareFolder(localPath)
}

// PostShareToChat publishes an existing catalog share card into its room chat.
func (a *App) PostShareToChat(roomID, shareID string) error {
	c, err := a.requireCommunity()
	if err != nil {
		return err
	}
	return c.PostShareToChat(roomID, shareID)
}

// SearchMediaForShare searches online metadata & covers by share category (Steam for games, iTunes/TVMaze for video, iTunes for music, OpenLibrary for books).
func (a *App) SearchMediaForShare(category, query string) ([]community.MediaSearchResult, error) {
	q := strings.TrimSpace(query)
	if q == "" {
		return []community.MediaSearchResult{}, nil
	}
	cat := community.NormalizeShareCategory(category)
	if cat == community.ShareCategoryGame || cat == "" {
		steamItems, err := a.SearchSteamForShare(q)
		if err != nil {
			return []community.MediaSearchResult{}, err
		}
		out := make([]community.MediaSearchResult, 0, len(steamItems))
		for _, item := range steamItems {
			appID, _ := item["appId"].(int)
			title, _ := item["title"].(string)
			hdr, _ := item["headerImage"].(string)
			out = append(out, community.MediaSearchResult{
				Source:   "Steam",
				Title:    title,
				Subtitle: "Steam #" + strconvI(appID),
				CoverURL: hdr,
				AppID:    appID,
			})
		}
		return out, nil
	}
	baseCtx := a.ctx
	if baseCtx == nil {
		baseCtx = context.Background()
	}
	return community.SearchMediaForShare(baseCtx, cat, q)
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
