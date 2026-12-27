package community

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"

	"gamevault/pkg/community/crypto"
	"gamevault/pkg/database"
	"gamevault/pkg/signalproto"
)

const (
	qualityBackupMaxBytes   = 90 << 20
	backupRoomKeySize       = 32
	pendingProfileDirName   = "pending-profile"
	pendingProfileReadyFile = "ready"
	pendingProfileDataFile  = "data.json"
)

type backupRoom struct {
	Record database.CommunityRoomRecord
	Key    []byte
}

type qualityBackup struct {
	Rooms  []backupRoom
	Rights []database.QualityRow
}

func (s *CommunityService) ExportQualityProfile(pass string) ([]byte, error) {
	rooms, err := s.db.GetCommunityRooms()
	if err != nil {
		return nil, err
	}
	var v qualityBackup
	for _, r := range rooms {
		v.Rooms = append(v.Rooms, backupRoom{r, r.RoomKey})
	}
	for _, kind := range []string{qStoreReceipt, qStoreVerified} {
		rows, err := s.db.QualityRows(s.id.PeerID, "", kind)
		if err != nil {
			return nil, err
		}
		v.Rights = append(v.Rights, rows...)
	}
	data, err := json.Marshal(v)
	if err != nil {
		return nil, err
	}
	if len(data) > qualityBackupMaxBytes {
		return nil, errors.New("слишком большой профиль для переноса")
	}
	return crypto.ExportProfile(s.id, pass, data)
}

func validateBackupRoom(br backupRoom, peer string) (database.CommunityRoomRecord, bool, error) {
	r := br.Record
	var m crypto.RoomManifest
	if json.Unmarshal([]byte(r.ManifestJSON), &m) != nil ||
		m.RoomID != r.RoomID ||
		len(br.Key) != backupRoomKeySize ||
		m.KeyEpoch != r.KeyEpoch ||
		r.RendezvousID != signalproto.DeriveRendezvousID(r.RoomID) {
		return r, false, errors.New("неверные данные комнаты")
	}
	if r.ManifestVersion == 0 {
		if _, err := m.OwnerPeerID(); err != nil || len(m.Moderators) > 0 || len(m.BannedPeers) > 0 || m.Version != 1 {
			return r, false, errors.New("недействительные данные профиля")
		}
	} else if m.VerifyStandalone() != nil || m.Version != r.ManifestVersion {
		return r, false, errors.New("подпись комнаты не подтверждена")
	}
	if m.IsBanned(peer) {
		return r, false, nil
	}
	r.RoomKey = br.Key
	return r, true, nil
}

func validateBackupRight(row database.QualityRow, peer string) error {
	bad := errors.New("недействительные данные профиля")
	switch row.Kind {
	case qStoreReceipt:
		var r deliveryReceipt
		if json.Unmarshal([]byte(row.Payload), &r) != nil ||
			!r.valid() ||
			r.To != peer ||
			r.Room != row.Room ||
			r.key() != row.Key ||
			row.Revision != r.Revision {
			return bad
		}
	case qStoreVerified:
		var m SharedFolderManifest
		if json.Unmarshal([]byte(row.Payload), &m) != nil ||
			VerifyShareManifest(&m, true) != nil ||
			m.RoomID != row.Room ||
			row.Key != qKey(m.ShareID, m.ManifestHash) ||
			row.Revision != 1 {
			return bad
		}
	default:
		return bad
	}
	return nil
}

func (v qualityBackup) validate(peer string) ([]database.CommunityRoomRecord, error) {
	rooms := make([]database.CommunityRoomRecord, 0, len(v.Rooms))
	for _, br := range v.Rooms {
		room, keep, err := validateBackupRoom(br, peer)
		if err != nil {
			return nil, err
		}
		if keep {
			rooms = append(rooms, room)
		}
	}
	for _, row := range v.Rights {
		if err := validateBackupRight(row, peer); err != nil {
			return nil, err
		}
	}
	return rooms, nil
}

func (s *CommunityService) writePreviousProfileBackup(pass string) (string, error) {
	backup, err := s.ExportQualityProfile(pass)
	if err != nil {
		return "", err
	}
	file, err := os.CreateTemp(s.appDataDir, "previous-profile-*.ducke-key")
	if err != nil {
		return "", err
	}
	name := file.Name()
	cleanup := true
	defer func() {
		if cleanup {
			_ = os.Remove(name)
		}
	}()
	if _, err = file.Write(backup); err == nil {
		err = file.Sync()
	}
	closeErr := file.Close()
	if err != nil {
		return "", err
	}
	if closeErr != nil {
		return "", closeErr
	}
	cleanup = false
	return name, nil
}

func (s *CommunityService) stagePendingProfile(id *crypto.Identity, v qualityBackup) error {
	dir := filepath.Join(s.appDataDir, pendingProfileDirName)
	if err := crypto.SaveIdentity(dir, id); err != nil {
		return err
	}
	if err := os.WriteFile(filepath.Join(dir, pendingProfileDataFile), []byte(qJSON(v)), 0600); err != nil {
		return err
	}
	return os.WriteFile(filepath.Join(dir, pendingProfileReadyFile), []byte(s.id.PeerID), 0600)
}

func (s *CommunityService) ImportQualityProfile(data []byte, pass string) (string, error) {
	var extra json.RawMessage
	id, err := crypto.ImportProfile(data, pass, &extra)
	if err != nil {
		return "", err
	}
	var v qualityBackup
	if len(extra) > 0 {
		if err = json.Unmarshal(extra, &v); err != nil {
			return "", err
		}
	}
	rooms, err := v.validate(id.PeerID)
	if err != nil {
		return "", err
	}
	if id.PeerID == s.id.PeerID {
		return id.PeerID, s.db.ActivateQualityProfile(id.PeerID, id.PeerID, rooms, v.Rights)
	}
	// Defer identity changes until restart so old connections never see the
	// new profile. The marker is written last and removed only after commit.
	readyPath := filepath.Join(s.appDataDir, pendingProfileDirName, pendingProfileReadyFile)
	if _, err = os.Stat(readyPath); err == nil {
		return "", errors.New("перезапустите Ducke для завершения импорта")
	}
	backupPath, err := s.writePreviousProfileBackup(pass)
	if err != nil {
		return "", err
	}
	if err = s.stagePendingProfile(id, v); err != nil {
		return "", err
	}
	return "restart:" + backupPath, nil
}

func ApplyPendingProfile(root string, db *database.Database) error {
	dir := filepath.Join(root, pendingProfileDirName)
	readyPath := filepath.Join(dir, pendingProfileReadyFile)
	from, err := os.ReadFile(readyPath)
	if os.IsNotExist(err) {
		return nil
	}
	if err != nil {
		return err
	}
	if _, err = os.Stat(crypto.IdentityFilePath(dir)); err != nil {
		return err
	}
	id, err := crypto.LoadOrCreateIdentity(dir)
	if err != nil {
		return err
	}
	raw, err := os.ReadFile(filepath.Join(dir, pendingProfileDataFile))
	if err != nil {
		return err
	}
	var v qualityBackup
	if err = json.Unmarshal(raw, &v); err != nil {
		return err
	}
	rooms, err := v.validate(id.PeerID)
	if err != nil {
		return err
	}
	if err = db.ActivateQualityProfile(string(from), id.PeerID, rooms, v.Rights); err != nil {
		return err
	}
	if err = crypto.SaveIdentity(root, id); err != nil {
		return err
	}
	if err = os.Remove(readyPath); err != nil {
		return err
	}
	_ = os.Remove(filepath.Join(dir, pendingProfileDataFile))
	_ = os.Remove(crypto.IdentityFilePath(dir))
	return nil
}
