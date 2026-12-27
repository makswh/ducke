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
	for _, kind := range []string{"receipt", "verified"} {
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
	if len(data) > 90<<20 {
		return nil, errors.New("слишком большой профиль для переноса")
	}
	return crypto.ExportProfile(s.id, pass, data)
}
func (v qualityBackup) validate(peer string) ([]database.CommunityRoomRecord, error) {
	var rooms []database.CommunityRoomRecord
	bad := errors.New("недействительные данные профиля")
	for _, br := range v.Rooms {
		r := br.Record
		var m crypto.RoomManifest
		if json.Unmarshal([]byte(r.ManifestJSON), &m) != nil || m.RoomID != r.RoomID || len(br.Key) != 32 || m.KeyEpoch != r.KeyEpoch || r.RendezvousID != signalproto.DeriveRendezvousID(r.RoomID) {
			return nil, errors.New("неверные данные комнаты")
		}
		if r.ManifestVersion == 0 {
			if _, err := m.OwnerPeerID(); err != nil || len(m.Moderators) > 0 || len(m.BannedPeers) > 0 || m.Version != 1 {
				return nil, bad
			}
		} else if m.VerifyStandalone() != nil || m.Version != r.ManifestVersion {
			return nil, errors.New("подпись комнаты не подтверждена")
		}
		if m.IsBanned(peer) {
			continue
		}
		r.RoomKey = br.Key
		rooms = append(rooms, r)
	}
	for _, row := range v.Rights {
		switch row.Kind {
		case "receipt":
			var r deliveryReceipt
			if json.Unmarshal([]byte(row.Payload), &r) != nil || !r.valid() || r.To != peer || r.Room != row.Room || r.key() != row.Key || row.Revision != r.Revision {
				return nil, bad
			}
		case "verified":
			var m SharedFolderManifest
			if json.Unmarshal([]byte(row.Payload), &m) != nil || VerifyShareManifest(&m, true) != nil || m.RoomID != row.Room || row.Key != qKey(m.ShareID, m.ManifestHash) || row.Revision != 1 {
				return nil, bad
			}
		default:
			return nil, bad
		}
	}
	return rooms, nil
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
	dir := filepath.Join(s.appDataDir, "pending-profile")
	if _, err = os.Stat(filepath.Join(dir, "ready")); err == nil {
		return "", errors.New("перезапустите Ducke для завершения импорта")
	}
	backup, err := s.ExportQualityProfile(pass)
	if err != nil {
		return "", err
	}
	file, err := os.CreateTemp(s.appDataDir, "previous-profile-*.ducke-key")
	if err != nil {
		return "", err
	}
	_, err = file.Write(backup)
	if err == nil {
		err = file.Sync()
	}
	closeErr := file.Close()
	if err != nil {
		return "", err
	}
	if closeErr != nil {
		return "", closeErr
	}
	if err = crypto.SaveIdentity(dir, id); err != nil {
		return "", err
	}
	if err = os.WriteFile(filepath.Join(dir, "data.json"), []byte(qJSON(v)), 0600); err != nil {
		return "", err
	}
	if err = os.WriteFile(filepath.Join(dir, "ready"), []byte(s.id.PeerID), 0600); err != nil {
		return "", err
	}
	return "restart:" + file.Name(), nil
}
func ApplyPendingProfile(root string, db *database.Database) error {
	dir := filepath.Join(root, "pending-profile")
	path := filepath.Join(dir, "ready")
	from, err := os.ReadFile(path)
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
	raw, err := os.ReadFile(filepath.Join(dir, "data.json"))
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
	if err = os.Remove(path); err != nil {
		return err
	}
	_ = os.Remove(filepath.Join(dir, "data.json"))
	_ = os.Remove(crypto.IdentityFilePath(dir))
	return nil
}
