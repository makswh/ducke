package database

// Quality documents are scoped to a local profile. A row is the latest signed
// revision of one logical object. Local-only kinds never join room replication.
type QualityRow struct {
	Room, Kind, Key, Payload string
	Revision                 int64
}

func (d *Database) migrateQuality() error {
	_, err := d.db.Exec(`CREATE TABLE IF NOT EXISTS community_quality_v1 (
		profile    TEXT    NOT NULL,
		room       TEXT    NOT NULL,
		kind       TEXT    NOT NULL,
		object_key TEXT    NOT NULL,
		revision   INTEGER NOT NULL,
		payload    TEXT    NOT NULL,
		PRIMARY KEY(profile, room, kind, object_key)
	) WITHOUT ROWID;`)
	return err
}

func (d *Database) QualityRows(profile, room, kind string) ([]QualityRow, error) {
	q := `SELECT room, kind, object_key, revision, payload FROM community_quality_v1 WHERE profile = ?`
	args := []any{profile}
	if room != "" {
		q += ` AND room = ?`
		args = append(args, room)
	}
	if kind != "" {
		q += ` AND kind = ?`
		args = append(args, kind)
	} else {
		q += ` AND kind NOT IN ('sent', 'receipt', 'verified', 'archive', 'prefs')`
	}
	rows, err := d.db.Query(q+` ORDER BY room, kind, object_key`, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []QualityRow
	for rows.Next() {
		var r QualityRow
		if err = rows.Scan(&r.Room, &r.Kind, &r.Key, &r.Revision, &r.Payload); err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

func (d *Database) QualityItem(profile, room, kind, key string) string {
	var raw string
	_ = d.db.QueryRow(
		`SELECT payload FROM community_quality_v1 WHERE profile = ? AND room = ? AND kind = ? AND object_key = ?`,
		profile, room, kind, key,
	).Scan(&raw)
	return raw
}

func (d *Database) SaveQuality(profile string, items ...QualityRow) (bool, error) {
	d.writeMu.Lock()
	defer d.writeMu.Unlock()
	tx, err := d.db.Begin()
	if err != nil {
		return false, err
	}
	defer tx.Rollback()
	changed := false
	for _, r := range items {
		res, e := tx.Exec(`
			INSERT INTO community_quality_v1 (profile, room, kind, object_key, revision, payload)
			VALUES (?, ?, ?, ?, ?, ?)
			ON CONFLICT(profile, room, kind, object_key) DO UPDATE SET
				revision = excluded.revision,
				payload  = excluded.payload
			WHERE excluded.revision > revision
			   OR (excluded.revision = revision AND excluded.payload > payload)
		`, profile, r.Room, r.Kind, r.Key, r.Revision, r.Payload)
		if e != nil {
			return false, e
		}
		n, _ := res.RowsAffected()
		changed = changed || n > 0
	}
	return changed, tx.Commit()
}
