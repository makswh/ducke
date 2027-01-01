package main

import (
	"gamevault/pkg/appevents"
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

// CommunityAPI exposes CommunityAPI RPC methods as a Wails v3 service.
type CommunityAPI struct {
	app *App
}

func NewCommunityAPI(app *App) *CommunityAPI {
	return &CommunityAPI{app: app}
}

func (s *CommunityAPI) requireCommunity() (*community.CommunityService, error) {
	if s.app.community == nil {
		return nil, errors.New("сервис «Сообщество» не инициализирован")
	}
	return s.app.community, nil
}

// GetCommunityStatus returns signaling connection status, PeerID, nickname, and unread total.
func (s *CommunityAPI) GetCommunityStatus() community.CommunityStatus {
	if s.app.community == nil {
		return community.CommunityStatus{State: "disconnected"}
	}
	return s.app.community.GetStatus()
}

// UpdateCommunityProfile updates nickname and optional local avatar image.
func (s *CommunityAPI) UpdateCommunityProfile(nickname, avatarPath string) error {
	c, err := s.requireCommunity()
	if err != nil {
		return err
	}
	return c.UpdateProfile(nickname, avatarPath)
}

// ExportCommunityKey opens a save dialog and writes an Argon2id+XChaCha20-Poly1305 encrypted .ducke-key backup.
func (s *CommunityAPI) ExportCommunityKey(passphrase string) (string, error) {
	c, err := s.requireCommunity()
	if err != nil {
		return "", err
	}
	target, err := s.app.saveFileDialog(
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
func (s *CommunityAPI) ImportCommunityKey(passphrase string) (string, error) {
	c, err := s.requireCommunity()
	if err != nil {
		return "", err
	}
	src, err := s.app.openFileDialog(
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
func (s *CommunityAPI) TestSignalingServer(url string) community.SignalTestResult {
	if s.app.community == nil {
		return community.SignalTestResult{URL: url, Error: "Сервис не готов"}
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	return community.TestSignalingServer(ctx, s.app.community.Identity(), strings.TrimSpace(url))
}

// SelectImageFile opens a native file picker for images (avatars, covers, chat attachments).
func (s *CommunityAPI) SelectImageFile() (string, error) {
	return s.app.openFileDialog(
		"Выберите изображение",
		"",
		fileFilter{DisplayName: "Images (*.png;*.jpg;*.jpeg;*.webp)", Pattern: "*.png;*.jpg;*.jpeg;*.webp"},
	)
}

// GetCommunityRooms returns all joined community rooms.
func (s *CommunityAPI) GetCommunityRooms() ([]community.RoomSummaryDTO, error) {
	c, err := s.requireCommunity()
	if err != nil {
		return []community.RoomSummaryDTO{}, err
	}
	return c.GetRooms()
}

// CreateCommunityRoom creates a new room owned by this identity.
func (s *CommunityAPI) CreateCommunityRoom(req community.CreateRoomRequest) (*community.RoomSummaryDTO, error) {
	c, err := s.requireCommunity()
	if err != nil {
		return nil, err
	}
	return c.CreateRoom(req)
}

// JoinCommunityRoomByInvite joins a private or public room via ducke://room/... invite link.
func (s *CommunityAPI) JoinCommunityRoomByInvite(inviteCode string) (*community.RoomSummaryDTO, error) {
	c, err := s.requireCommunity()
	if err != nil {
		return nil, err
	}
	return c.JoinRoomByInvite(inviteCode)
}

// JoinPublicCommunityRoom joins a public room directly from the signaling directory.
func (s *CommunityAPI) JoinPublicCommunityRoom(card signalproto.PublicRoomCard, password string) (*community.RoomSummaryDTO, error) {
	c, err := s.requireCommunity()
	if err != nil {
		return nil, err
	}
	return c.JoinPublicRoom(card, password)
}

// LeaveCommunityRoom leaves and deletes local state for a room (non-owners only).
func (s *CommunityAPI) LeaveCommunityRoom(roomID string) error {
	c, err := s.requireCommunity()
	if err != nil {
		return err
	}
	return c.LeaveRoom(roomID)
}

// CheckRoomLeaveStatus reports whether the current user can leave, delete, or must transfer ownership first.
func (s *CommunityAPI) CheckRoomLeaveStatus(roomID string) (*community.RoomLeaveCheckDTO, error) {
	c, err := s.requireCommunity()
	if err != nil {
		return nil, err
	}
	return c.CheckRoomLeaveStatus(roomID)
}

// OfferRoomOwnership sends a signed two-step ownership transfer offer (owner only).
func (s *CommunityAPI) OfferRoomOwnership(roomID, targetPeerID string) error {
	c, err := s.requireCommunity()
	if err != nil {
		return err
	}
	return c.OfferRoomOwnership(roomID, targetPeerID)
}

// CancelRoomOwnershipOffer revokes a pending ownership transfer offer (owner only).
func (s *CommunityAPI) CancelRoomOwnershipOffer(roomID string) error {
	c, err := s.requireCommunity()
	if err != nil {
		return err
	}
	return c.CancelRoomOwnershipOffer(roomID)
}

// AcceptRoomOwnership accepts a pending ownership transfer offer addressed to the current user.
func (s *CommunityAPI) AcceptRoomOwnership(roomID string) error {
	c, err := s.requireCommunity()
	if err != nil {
		return err
	}
	return c.AcceptRoomOwnership(roomID)
}

// DeclineRoomOwnership declines a pending ownership transfer offer addressed to the current user.
func (s *CommunityAPI) DeclineRoomOwnership(roomID string) error {
	c, err := s.requireCommunity()
	if err != nil {
		return err
	}
	return c.DeclineRoomOwnership(roomID)
}

// DeleteEmptyCommunityRoom deletes an empty room (owner only, exact title confirmation required).
func (s *CommunityAPI) DeleteEmptyCommunityRoom(roomID, confirmTitle string) error {
	c, err := s.requireCommunity()
	if err != nil {
		return err
	}
	return c.DeleteEmptyRoom(roomID, confirmTitle)
}

// GetRoomInviteLink generates the ducke://room/... invite string for a room.
func (s *CommunityAPI) GetRoomInviteLink(roomID string) (string, error) {
	c, err := s.requireCommunity()
	if err != nil {
		return "", err
	}
	return c.GetRoomInviteLink(roomID)
}

// UpdateCommunityRoom updates title, description, tags, and public visibility (owner only).
func (s *CommunityAPI) UpdateCommunityRoom(roomID, title, description string, tags []string, isPublic bool) error {
	c, err := s.requireCommunity()
	if err != nil {
		return err
	}
	return c.UpdateRoomInfo(roomID, title, description, tags, isPublic)
}

// ListPublicCommunityRooms queries the active signaling server's ephemeral public directory.
func (s *CommunityAPI) ListPublicCommunityRooms(query, tag string) ([]signalproto.PublicRoomCard, error) {
	c, err := s.requireCommunity()
	if err != nil {
		return []signalproto.PublicRoomCard{}, err
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	return c.ListPublicRooms(ctx, query, tag)
}

// GetRoomMembers returns online members, roles, and NAT connection types.
func (s *CommunityAPI) GetRoomMembers(roomID string) ([]community.RoomMemberDTO, error) {
	c, err := s.requireCommunity()
	if err != nil {
		return []community.RoomMemberDTO{}, err
	}
	return c.GetRoomMembers(roomID)
}

// SetRoomModerator grants or revokes moderator rights (owner only).
func (s *CommunityAPI) SetRoomModerator(roomID, peerID string, isMod bool) error {
	c, err := s.requireCommunity()
	if err != nil {
		return err
	}
	return c.SetRoomModerator(roomID, peerID, isMod)
}

// BanRoomPeer bans a member and rotates the room's encryption key epoch.
func (s *CommunityAPI) BanRoomPeer(roomID, peerID string) error {
	c, err := s.requireCommunity()
	if err != nil {
		return err
	}
	return c.BanRoomPeer(roomID, peerID)
}

// UnbanRoomPeer removes a peer from the room's banned list (owner or moderator).
func (s *CommunityAPI) UnbanRoomPeer(roomID, peerID string) error {
	c, err := s.requireCommunity()
	if err != nil {
		return err
	}
	return c.UnbanRoomPeer(roomID, peerID)
}

// RotateCommunityRoomKey generates a new encryption key epoch and distributes it pairwise (owner only).
func (s *CommunityAPI) RotateCommunityRoomKey(roomID string) error {
	c, err := s.requireCommunity()
	if err != nil {
		return err
	}
	return c.RotateRoomKey(roomID)
}

// GetRoomBannedPeers returns the room's banned peer list enriched with cached profiles.
func (s *CommunityAPI) GetRoomBannedPeers(roomID string) ([]community.BannedPeerDTO, error) {
	c, err := s.requireCommunity()
	if err != nil {
		return []community.BannedPeerDTO{}, err
	}
	return c.GetBannedPeers(roomID)
}

// DeleteRoomMessage deletes a message locally and broadcasts a signed deletion tombstone.
func (s *CommunityAPI) DeleteRoomMessage(roomID, msgID string) error {
	c, err := s.requireCommunity()
	if err != nil {
		return err
	}
	return c.DeleteRoomMessage(roomID, msgID)
}

// GetRoomMessages returns chronological paginated room messages.
func (s *CommunityAPI) GetRoomMessages(roomID string, beforeTs int64, limit int) ([]database.CommunityMessageRecord, error) {
	return s.app.db.GetCommunityMessages(roomID, beforeTs, limit)
}

// SendRoomMessage sends an E2EE text message to a room.
func (s *CommunityAPI) SendRoomMessage(roomID, body, replyToMsgID string) (database.CommunityMessageRecord, error) {
	c, err := s.requireCommunity()
	if err != nil {
		return database.CommunityMessageRecord{}, err
	}
	return c.SendRoomMessage(roomID, "text", body, replyToMsgID, "")
}

// SendRoomImage sends an E2EE image attachment (≤ 10 MiB) to a room.
func (s *CommunityAPI) SendRoomImage(roomID, imagePath, caption string) (database.CommunityMessageRecord, error) {
	c, err := s.requireCommunity()
	if err != nil {
		return database.CommunityMessageRecord{}, err
	}
	return c.SendRoomImage(roomID, imagePath, caption)
}

// InspectChatImageFile validates a local image file and returns a bounded data URL preview for staging.
func (s *CommunityAPI) InspectChatImageFile(filePath string) (*community.ChatImagePreviewDTO, error) {
	return community.InspectChatImageFile(filePath)
}

// SendRoomImageWithReply sends an E2EE image attachment to a room with an optional reply target.
func (s *CommunityAPI) SendRoomImageWithReply(roomID, imagePath, caption, replyToMsgID string) (database.CommunityMessageRecord, error) {
	c, err := s.requireCommunity()
	if err != nil {
		return database.CommunityMessageRecord{}, err
	}
	return c.SendRoomImageWithReply(roomID, imagePath, caption, replyToMsgID)
}

// SendRoomImageDataURL sends an E2EE image from a validated base64 data URL (e.g. clipboard paste) to a room.
func (s *CommunityAPI) SendRoomImageDataURL(roomID, dataURL, fileName, caption, replyToMsgID string) (database.CommunityMessageRecord, error) {
	c, err := s.requireCommunity()
	if err != nil {
		return database.CommunityMessageRecord{}, err
	}
	return c.SendRoomImageDataURL(roomID, dataURL, fileName, caption, replyToMsgID)
}

// MarkRoomRead clears unread message counters for a room.
func (s *CommunityAPI) MarkRoomRead(roomID string) error {
	err := s.app.db.UpdateCommunityRoomUnread(roomID, 0, time.Now().Unix())
	if err == nil && s.app.community != nil {
		s.app.emitEvent(appevents.CommunityState, s.app.community.GetStatus())
	}
	return err
}

// GetDMConversations returns all DM conversation threads.
func (s *CommunityAPI) GetDMConversations() ([]database.CommunityDMConversation, error) {
	return s.app.db.GetCommunityDMConversations()
}

// GetDMMessages returns chronological paginated direct messages with peerID.
func (s *CommunityAPI) GetDMMessages(peerID string, beforeTs int64, limit int) ([]database.CommunityDMRecord, error) {
	_ = s.app.db.MarkDMRead(peerID)
	return s.app.db.GetCommunityDMs(peerID, beforeTs, limit)
}

// SendDirectMessage sends an E2EE direct message (queued in outbox if peer is offline).
func (s *CommunityAPI) SendDirectMessage(peerID, body, replyToMsgID string) (database.CommunityDMRecord, error) {
	c, err := s.requireCommunity()
	if err != nil {
		return database.CommunityDMRecord{}, err
	}
	return c.SendDirectMessage(peerID, "text", body, replyToMsgID, "")
}

// SendDirectImage sends an E2EE image attachment in a DM.
func (s *CommunityAPI) SendDirectImage(peerID, imagePath, caption string) (database.CommunityDMRecord, error) {
	c, err := s.requireCommunity()
	if err != nil {
		return database.CommunityDMRecord{}, err
	}
	return c.SendDirectImage(peerID, imagePath, caption)
}

// SendDirectImageWithReply sends an E2EE image attachment in a DM with an optional reply target.
func (s *CommunityAPI) SendDirectImageWithReply(peerID, imagePath, caption, replyToMsgID string) (database.CommunityDMRecord, error) {
	c, err := s.requireCommunity()
	if err != nil {
		return database.CommunityDMRecord{}, err
	}
	return c.SendDirectImageWithReply(peerID, imagePath, caption, replyToMsgID)
}

// SendDirectImageDataURL sends an E2EE image from a validated base64 data URL (e.g. clipboard paste) in a DM.
func (s *CommunityAPI) SendDirectImageDataURL(peerID, dataURL, fileName, caption, replyToMsgID string) (database.CommunityDMRecord, error) {
	c, err := s.requireCommunity()
	if err != nil {
		return database.CommunityDMRecord{}, err
	}
	return c.SendDirectImageDataURL(peerID, dataURL, fileName, caption, replyToMsgID)
}

// GetCommunityMediaDataURL fetches a cached (or peer-supplied) E2EE media blob as a validated image data URL.
func (s *CommunityAPI) GetCommunityMediaDataURL(hash string) (string, error) {
	return s.GetCommunityMediaDataURLScoped(hash, "", "")
}

// GetCommunityMediaDataURLScoped fetches an image strictly from peers authorized for the given scope
// ("dm" -> only targetID, "room" -> only room members) and enforces safe raster MIME validation.
func (s *CommunityAPI) GetCommunityMediaDataURLScoped(hash, scope, targetID string) (string, error) {
	c, err := s.requireCommunity()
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
func (s *CommunityAPI) SelectChatFile() (string, error) {
	return s.app.openFileDialog(
		"Выберите файл для отправки",
		"",
		fileFilter{DisplayName: "Все файлы (*.*)", Pattern: "*.*"},
	)
}

// InspectChatFile runs filename sanitization, extension risk classification, and magic-byte anti-spoofing checks.
func (s *CommunityAPI) InspectChatFile(filePath string) (community.FileInspection, error) {
	c, err := s.requireCommunity()
	if err != nil {
		return community.FileInspection{}, err
	}
	return c.InspectChatFile(filePath)
}

// SendRoomFile validates, indexes, seeds directly from disk, and broadcasts a file message to a room.
func (s *CommunityAPI) SendRoomFile(roomID, filePath, caption, replyToMsgID string) (database.CommunityMessageRecord, error) {
	c, err := s.requireCommunity()
	if err != nil {
		return database.CommunityMessageRecord{}, err
	}
	baseCtx := s.app.ctx
	if baseCtx == nil {
		baseCtx = context.Background()
	}
	return c.SendRoomFile(baseCtx, roomID, filePath, caption, replyToMsgID)
}

// SendDirectFile validates, indexes, seeds strictly for peerID, and sends a file message in a DM.
func (s *CommunityAPI) SendDirectFile(peerID, filePath, caption, replyToMsgID string) (database.CommunityDMRecord, error) {
	c, err := s.requireCommunity()
	if err != nil {
		return database.CommunityDMRecord{}, err
	}
	baseCtx := s.app.ctx
	if baseCtx == nil {
		baseCtx = context.Background()
	}
	return c.SendDirectFile(baseCtx, peerID, filePath, caption, replyToMsgID)
}

// GetChatFileStatuses returns local existence, independent risk classification, and online seeder counts.
func (s *CommunityAPI) GetChatFileStatuses(fileIDs []string) (map[string]community.ChatFileStatusDTO, error) {
	c, err := s.requireCommunity()
	if err != nil {
		return map[string]community.ChatFileStatusDTO{}, err
	}
	return c.GetChatFileStatuses(fileIDs), nil
}

// StartChatFileDownload validates file safety, prompts "Save As..." with a sanitized filename,
// and enqueues a P2P Swarm download integrated with the unified Downloads manager.
func (s *CommunityAPI) StartChatFileDownload(fileID string) (string, error) {
	c, err := s.requireCommunity()
	if err != nil {
		return "", err
	}
	if s.app.downloader == nil {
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
	target, err := s.app.saveFileDialog("Сохранить файл", safeName)
	if err != nil || target == "" {
		return "", err
	}
	return s.app.downloader.StartP2PChatFileDownload(downloader.P2PChatFileDownloadRequest{
		FileID:       rec.FileID,
		RoomID:       rec.RoomID,
		ManifestHash: rec.ManifestHash,
		FileName:     safeName,
		TotalBytes:   rec.TotalBytes,
		DestFilePath: target,
	})
}

// RevealChatFileInFolder highlights a saved chat file in the OS file manager without executing it.
func (s *CommunityAPI) RevealChatFileInFolder(filePath string) error {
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
func (s *CommunityAPI) GetRoomShares(roomID string) ([]community.ShareDTO, error) {
	c, err := s.requireCommunity()
	if err != nil {
		return []community.ShareDTO{}, err
	}
	return c.GetRoomShares(roomID)
}

// CreateSharedFolder indexes a local directory with BLAKE3 and publishes it to the room.
func (s *CommunityAPI) CreateSharedFolder(req community.CreateShareRequest) (*community.ShareDTO, error) {
	c, err := s.requireCommunity()
	if err != nil {
		return nil, err
	}
	baseCtx := s.app.ctx
	if baseCtx == nil {
		baseCtx = context.Background()
	}
	return c.IndexAndPublishFolder(baseCtx, req)
}

// StartSharedFolderIndex launches folder BLAKE3 hashing in the background and returns the task descriptor immediately.
func (s *CommunityAPI) StartSharedFolderIndex(req community.CreateShareRequest) (community.IndexTaskDTO, error) {
	c, err := s.requireCommunity()
	if err != nil {
		return community.IndexTaskDTO{}, err
	}
	return c.StartIndexAndPublishFolder(req)
}

// GetCommunityIndexTasks lists active and recent folder-hashing tasks for a room.
func (s *CommunityAPI) GetCommunityIndexTasks(roomID string) []community.IndexTaskDTO {
	if s.app.community == nil {
		return []community.IndexTaskDTO{}
	}
	return s.app.community.GetIndexTasks(roomID)
}

// CancelCommunityIndexTask cancels an active folder-hashing task.
func (s *CommunityAPI) CancelCommunityIndexTask(taskID string) error {
	c, err := s.requireCommunity()
	if err != nil {
		return err
	}
	return c.CancelIndexTask(taskID)
}

// ClearCommunityIndexTasks clears finished, cancelled, and failed hashing tasks for a room.
func (s *CommunityAPI) ClearCommunityIndexTasks(roomID string) {
	if s.app.community != nil {
		s.app.community.ClearFinishedIndexTasks(roomID)
	}
}

// GetRoomUploadActivity lists peers currently downloading (or recently downloaded) locally seeded shares in a room.
func (s *CommunityAPI) GetRoomUploadActivity(roomID string) []community.UploadSessionDTO {
	if s.app.community == nil {
		return []community.UploadSessionDTO{}
	}
	return s.app.community.GetRoomUploads(roomID)
}

// ClearRoomUploadActivity removes inactive outgoing upload entries for a room.
func (s *CommunityAPI) ClearRoomUploadActivity(roomID string) {
	if s.app.community != nil {
		s.app.community.ClearInactiveUploads(roomID)
	}
}

// UpdateSharedFolder edits metadata of an owned shared folder.
func (s *CommunityAPI) UpdateSharedFolder(req community.UpdateShareRequest) (*community.ShareDTO, error) {
	c, err := s.requireCommunity()
	if err != nil {
		return nil, err
	}
	return c.UpdateSharedFolder(req)
}

// DeleteSharedFolder removes a shared folder entry locally (and broadcasts signed deletion to the room if owner/moderator).
func (s *CommunityAPI) DeleteSharedFolder(roomID, shareID string) error {
	if s.app.community != nil {
		return s.app.community.DeleteSharedFolder(roomID, shareID)
	}
	err := s.app.db.DeleteCommunityShare(shareID)
	if err == nil {
		s.app.emitEvent(appevents.CommunitySharesUpdated, roomID)
	}
	return err
}

// ToggleShareSeeding enables or disables seeding for a locally available shared folder.
func (s *CommunityAPI) ToggleShareSeeding(shareID string, enabled bool) error {
	if s.app.community != nil {
		return s.app.community.SetShareSeeding(shareID, enabled)
	}
	rec, err := s.app.db.GetCommunityShare(shareID)
	if err != nil || rec == nil {
		return errors.New("раздача не найдена")
	}
	if err := s.app.db.SetShareSeeding(shareID, enabled, ""); err != nil {
		return err
	}
	s.app.emitEvent(appevents.CommunitySharesUpdated, rec.RoomID)
	return nil
}

// FetchShareManifestDetails fetches the verified full file list from online seeders.
func (s *CommunityAPI) FetchShareManifestDetails(roomID, shareID string) (*community.SharedFolderManifest, error) {
	c, err := s.requireCommunity()
	if err != nil {
		return nil, err
	}
	ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
	defer cancel()
	return c.FetchFullManifest(ctx, roomID, shareID)
}

// StartCommunityVideoStream starts or reuses a progressive P2P download and returns a loopback HTTP Range stream URL.
func (s *CommunityAPI) StartCommunityVideoStream(roomID, shareID, relPath string) (*community.StreamSessionDTO, error) {
	c, err := s.requireCommunity()
	if err != nil {
		return nil, err
	}
	rec, err := s.app.db.GetCommunityShare(shareID)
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
		if hasDiskJob && s.app.cfgManager != nil {
			dlRoot := s.app.cfgManager.GetSettings().DownloadPath
			if dlRoot != "" {
				fallbackLocalDir = filepath.Join(dlRoot, downloader.SanitizeFilename(rec.Title))
			}
		}
	}
	return c.StartVideoStream(ctx, roomID, shareID, relPath, downloadID, fallbackLocalDir)
}

// StopCommunityVideoStream closes a loopback HTTP streaming session without interrupting the background download.
func (s *CommunityAPI) StopCommunityVideoStream(token string) {
	if s.app.community != nil {
		s.app.community.StopVideoStream(token)
	}
}

// GetExternalVideoPlayers returns installed external video players (plus any user-configured path) and the OS default handler.
func (s *CommunityAPI) GetExternalVideoPlayers() []community.ExternalPlayerDTO {
	customPath := ""
	if s.app.cfgManager != nil {
		customPath = s.app.cfgManager.GetSettings().Community.CustomVideoPlayerPath
	}
	return community.DetectExternalVideoPlayersWithCustom(customPath)
}

// SelectExternalVideoPlayer opens a native file picker to choose a custom external video player executable.
func (s *CommunityAPI) SelectExternalVideoPlayer() (string, error) {
	if runtime.GOOS == "windows" {
		return s.app.openFileDialog(
			"Выберите видеоплеер",
			"",
			fileFilter{DisplayName: "Исполняемые файлы (*.exe)", Pattern: "*.exe"},
		)
	}
	return s.app.openFileDialog(
		"Выберите видеоплеер",
		"",
		fileFilter{DisplayName: "Все файлы (*)", Pattern: "*"},
	)
}

// OpenStreamInExternalPlayer launches a local loopback stream URL in the selected external video player.
func (s *CommunityAPI) OpenStreamInExternalPlayer(playerID, streamURL, title string) error {
	customPath := ""
	if s.app.cfgManager != nil {
		customPath = s.app.cfgManager.GetSettings().Community.CustomVideoPlayerPath
	}
	return community.OpenInExternalPlayerWithCustom(playerID, streamURL, title, customPath)
}

// StartCommunityShareDownload enqueues a community shared folder inside DownloadManager.
func (s *CommunityAPI) StartCommunityShareDownload(roomID, shareID, destPath string) (string, error) {
	return s.StartCommunityShareDownloadSelected(roomID, shareID, destPath, nil)
}

// StartCommunityShareDownloadSelected enqueues a full or selective community shared-folder download inside DownloadManager.
func (s *CommunityAPI) StartCommunityShareDownloadSelected(roomID, shareID, destPath string, selectedFiles []string) (string, error) {
	rec, err := s.app.db.GetCommunityShare(shareID)
	if err != nil || rec == nil || rec.RoomID != roomID {
		return "", errors.New("раздача не найдена")
	}
	cover := ""
	if rec.SteamAppID > 0 {
		if meta, err := s.app.db.GetSteamMetadataFromCache(rec.SteamAppID); err == nil && meta != nil {
			cover = meta.HeaderImage
			if cover == "" {
				cover = meta.CapsuleImage
			}
		}
	}
	var manifest community.SharedFolderManifest
	_ = json.Unmarshal([]byte(rec.ManifestJSON), &manifest)
	contentCategory := community.InferShareCategory(manifest.Category, rec.SteamAppID, rec.Tags, manifest.Files)
	return s.app.downloader.StartP2PDownload(downloader.P2PDownloadRequest{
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
func (s *CommunityAPI) CheckCommunityShareChanges(shareID string) (*community.ShareFolderDiffDTO, error) {
	c, err := s.requireCommunity()
	if err != nil {
		return nil, err
	}
	return c.CheckShareLocalChanges(shareID)
}

// ReindexSharedFolder starts a background re-indexing job for an owned share while preserving its ShareID and metadata.
func (s *CommunityAPI) ReindexSharedFolder(roomID, shareID string, postInChat bool) (community.IndexTaskDTO, error) {
	c, err := s.requireCommunity()
	if err != nil {
		return community.IndexTaskDTO{}, err
	}
	return c.ReindexSharedFolder(roomID, shareID, postInChat)
}

// ReconnectCommunityPeer triggers a fresh WebRTC handshake/ICE negotiation with peerID.
func (s *CommunityAPI) ReconnectCommunityPeer(peerID string) error {
	c, err := s.requireCommunity()
	if err != nil {
		return err
	}
	return c.ReconnectPeer(peerID)
}

// ReconnectRelayedRoomPeers restarts P2P links for all peers currently routed via TURN relay in roomID.
func (s *CommunityAPI) ReconnectRelayedRoomPeers(roomID string) (int, error) {
	c, err := s.requireCommunity()
	if err != nil {
		return 0, err
	}
	return c.ReconnectRelayedRoomPeers(roomID)
}

// GetCommunityNetworkDiagnostics reports VPN/TUN adapter hints and direct vs relayed peer counts.
func (s *CommunityAPI) GetCommunityNetworkDiagnostics() community.NetworkDiagnosticsDTO {
	if s.app.community == nil {
		return community.NetworkDiagnosticsDTO{VPNAdapters: []string{}}
	}
	return s.app.community.DiagnoseNetwork()
}

// SetRoomNotifyMode updates the per-room notification preference ("default" | "all" | "mentions" | "muted").
func (s *CommunityAPI) SetRoomNotifyMode(roomID, mode string) error {
	c, err := s.requireCommunity()
	if err != nil {
		return err
	}
	return c.SetRoomNotifyMode(roomID, mode)
}

// SearchRoomMessages performs Cyrillic-safe keyword search inside a room's chat history.
func (s *CommunityAPI) SearchRoomMessages(roomID, query string, limit int) ([]database.CommunityMessageRecord, error) {
	c, err := s.requireCommunity()
	if err != nil {
		return []database.CommunityMessageRecord{}, err
	}
	return c.SearchRoomMessages(roomID, query, limit)
}

// SearchDMMessages performs Cyrillic-safe keyword search inside a DM thread.
func (s *CommunityAPI) SearchDMMessages(peerID, query string, limit int) ([]database.CommunityDMRecord, error) {
	c, err := s.requireCommunity()
	if err != nil {
		return []database.CommunityDMRecord{}, err
	}
	return c.SearchDMMessages(peerID, query, limit)
}

// GetRoomMessagesAround returns a chronological slice of room messages centered around targetTs.
func (s *CommunityAPI) GetRoomMessagesAround(roomID string, targetTs int64) ([]database.CommunityMessageRecord, error) {
	c, err := s.requireCommunity()
	if err != nil {
		return []database.CommunityMessageRecord{}, err
	}
	return c.GetRoomMessagesAround(roomID, targetTs)
}

// GetDMMessagesAround returns a chronological slice of DM messages centered around targetTs.
func (s *CommunityAPI) GetDMMessagesAround(peerID string, targetTs int64) ([]database.CommunityDMRecord, error) {
	c, err := s.requireCommunity()
	if err != nil {
		return []database.CommunityDMRecord{}, err
	}
	return c.GetDMMessagesAround(peerID, targetTs)
}

// GetRoomChatMedia returns image/file attachments shared inside a room chat.
func (s *CommunityAPI) GetRoomChatMedia(roomID, kind string, limit int) ([]database.CommunityMessageRecord, error) {
	c, err := s.requireCommunity()
	if err != nil {
		return []database.CommunityMessageRecord{}, err
	}
	return c.GetRoomChatMedia(roomID, kind, limit)
}

// GetDMChatMedia returns image/file attachments shared inside a DM thread.
func (s *CommunityAPI) GetDMChatMedia(peerID, kind string, limit int) ([]database.CommunityDMRecord, error) {
	c, err := s.requireCommunity()
	if err != nil {
		return []database.CommunityDMRecord{}, err
	}
	return c.GetDMChatMedia(peerID, kind, limit)
}

// EditRoomMessage edits an own room message and broadcasts an encrypted edit envelope.
func (s *CommunityAPI) EditRoomMessage(roomID, msgID, newBody string) (database.CommunityMessageRecord, error) {
	c, err := s.requireCommunity()
	if err != nil {
		return database.CommunityMessageRecord{}, err
	}
	return c.EditRoomMessage(roomID, msgID, newBody)
}

// EditDirectMessage edits an outgoing DM message and notifies the peer if online.
func (s *CommunityAPI) EditDirectMessage(peerID, msgID, newBody string) (database.CommunityDMRecord, error) {
	c, err := s.requireCommunity()
	if err != nil {
		return database.CommunityDMRecord{}, err
	}
	return c.EditDirectMessage(peerID, msgID, newBody)
}

// SetRoomMessagePinned pins or unpins a room message (owner/moderator only).
func (s *CommunityAPI) SetRoomMessagePinned(roomID, msgID string, pinned bool) error {
	c, err := s.requireCommunity()
	if err != nil {
		return err
	}
	return c.SetRoomMessagePinned(roomID, msgID, pinned)
}

// GetRoomPinnedMessages returns active pinned messages for a room.
func (s *CommunityAPI) GetRoomPinnedMessages(roomID string) ([]community.PinnedMessageDTO, error) {
	c, err := s.requireCommunity()
	if err != nil {
		return []community.PinnedMessageDTO{}, err
	}
	return c.GetRoomPinnedMessages(roomID)
}

// SetCommunityPeerBlocked blocks or unblocks a peer locally for direct messages.
func (s *CommunityAPI) SetCommunityPeerBlocked(peerID string, blocked bool) error {
	c, err := s.requireCommunity()
	if err != nil {
		return err
	}
	return c.SetPeerBlocked(peerID, blocked)
}

// GetBlockedCommunityPeers returns locally blocked peers.
func (s *CommunityAPI) GetBlockedCommunityPeers() ([]community.BannedPeerDTO, error) {
	c, err := s.requireCommunity()
	if err != nil {
		return []community.BannedPeerDTO{}, err
	}
	return c.GetBlockedPeers()
}

// DeleteDMConversation deletes local DM history with peerID and stops seeding DM-scoped files.
func (s *CommunityAPI) DeleteDMConversation(peerID string) error {
	c, err := s.requireCommunity()
	if err != nil {
		return err
	}
	return c.DeleteDMConversation(peerID)
}

// InspectShareFolder inspects a local folder to suggest category, title, cover, and metadata hints.
func (s *CommunityAPI) InspectShareFolder(localPath string) (*community.FolderInspectionDTO, error) {
	return community.InspectShareFolder(localPath)
}

// PostShareToChat publishes an existing catalog share card into its room chat.
func (s *CommunityAPI) PostShareToChat(roomID, shareID string) error {
	c, err := s.requireCommunity()
	if err != nil {
		return err
	}
	return c.PostShareToChat(roomID, shareID)
}

// SearchMediaForShare searches online metadata & covers by share category (Steam for games, iTunes/TVMaze for video, iTunes for music, OpenLibrary for books).
func (s *CommunityAPI) SearchMediaForShare(category, query string) ([]community.MediaSearchResult, error) {
	q := strings.TrimSpace(query)
	if q == "" {
		return []community.MediaSearchResult{}, nil
	}
	cat := community.NormalizeShareCategory(category)
	if cat == community.ShareCategoryGame || cat == "" {
		steamItems, err := s.SearchSteamForShare(q)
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
	baseCtx := s.app.ctx
	if baseCtx == nil {
		baseCtx = context.Background()
	}
	return community.SearchMediaForShare(baseCtx, cat, q)
}

// SearchSteamForShare searches Steam Store games for linking a shared folder's metadata.
func (s *CommunityAPI) SearchSteamForShare(query string) ([]map[string]any, error) {
	if s.app.steamService == nil || strings.TrimSpace(query) == "" {
		return []map[string]any{}, nil
	}
	cands, err := s.app.steamService.SearchSteamCandidatesWithPriority(strings.TrimSpace(query), true)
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

