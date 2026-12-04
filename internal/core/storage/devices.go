package storage

import (
	"context"
	"errors"

	"github.com/egoist/mygo/plugins/sqlite"
)

type TrustLevel string

const (
	TrustTrusted   TrustLevel = "trusted"
	TrustBlocked   TrustLevel = "blocked"
	TrustTemporary TrustLevel = "temporary"
)

type Device struct {
	DeviceID      string
	DisplayName   string
	DeviceType    string
	PublicKeySPKI []byte
	TrustLevel    TrustLevel
	LastKnownIP   string
	LastKnownPort int
	LastSeenAt    int64
	CreatedAt     int64
}

const deviceColumns = `device_id, display_name, device_type, public_key_spki, trust_level, last_known_ip,
	last_known_port, last_seen_at, created_at`

const deviceReadColumns = `device_id,
	COALESCE((SELECT alias FROM device_aliases WHERE device_id = devices.device_id), display_name),
	device_type, public_key_spki, trust_level, last_known_ip, last_known_port, last_seen_at, created_at`

func decodeDevice(row []any) Device {
	return Device{
		DeviceID: row[0].(string), DisplayName: row[1].(string), DeviceType: row[2].(string),
		PublicKeySPKI: row[3].([]byte), TrustLevel: TrustLevel(row[4].(string)), LastKnownIP: stringValue(row[5]),
		LastKnownPort: int(intValue(row[6])), LastSeenAt: row[7].(int64), CreatedAt: row[8].(int64),
	}
}

// UpsertDevice persists a verified device record. Only pairing or explicit
// trust changes should supply a new trust level for an existing device.
func (d *DB) UpsertDevice(ctx context.Context, device Device) error {
	stmt := upsertDevice(device)
	return d.update(ctx, stmt.SQL, stmt.Args...)
}

func upsertDevice(device Device) sqlite.Statement {
	return sqlite.Statement{SQL: `INSERT INTO devices (` + deviceColumns + `)
		VALUES (?, ?, ?, ?, ?, NULLIF(?, ''), NULLIF(?, 0), ?, ?)
		ON CONFLICT(device_id) DO UPDATE SET
			display_name = excluded.display_name, device_type = excluded.device_type,
			public_key_spki = excluded.public_key_spki, trust_level = excluded.trust_level,
			last_known_ip = excluded.last_known_ip, last_known_port = excluded.last_known_port,
			last_seen_at = excluded.last_seen_at`, Args: []any{device.DeviceID, device.DisplayName, device.DeviceType,
		device.PublicKeySPKI, device.TrustLevel, device.LastKnownIP, device.LastKnownPort, device.LastSeenAt, device.CreatedAt}}
}

func (d *DB) TrustDevice(ctx context.Context, device Device) error {
	device.TrustLevel = TrustTrusted
	_, err := d.conn.Transaction(ctx, []sqlite.Statement{upsertDevice(device), {
		SQL: `INSERT INTO conversations (conv_id, conv_type, peer_device_id, updated_at)
			VALUES (?, 'trusted', ?, ?) ON CONFLICT(conv_id) DO UPDATE SET conv_type = 'trusted'`,
		Args: []any{"peer_" + device.DeviceID, device.DeviceID, device.LastSeenAt},
	}})
	return err
}

func (d *DB) GetDevice(ctx context.Context, deviceID string) (Device, error) {
	return queryOne(ctx, d, decodeDevice, `SELECT `+deviceReadColumns+` FROM devices WHERE device_id = ?`, deviceID)
}

// ListDevices returns all devices when trust is empty.
func (d *DB) ListDevices(ctx context.Context, trust TrustLevel) ([]Device, error) {
	return queryList(ctx, d, decodeDevice, `SELECT `+deviceReadColumns+` FROM devices
		WHERE (? = '' OR trust_level = ?) ORDER BY last_seen_at DESC, device_id`, trust, trust)
}

func (d *DB) SetTrustLevel(ctx context.Context, deviceID string, trust TrustLevel) error {
	return d.update(ctx, `UPDATE devices SET trust_level = ? WHERE device_id = ?`, trust, deviceID)
}

func (d *DB) RenameDevice(ctx context.Context, deviceID, displayName string) error {
	return d.update(ctx, `UPDATE devices SET display_name = ? WHERE device_id = ?`, displayName, deviceID)
}

func (d *DB) SetDeviceAlias(ctx context.Context, deviceID, alias string) error {
	if alias == "" {
		return d.update(ctx, `DELETE FROM device_aliases WHERE device_id = ?`, deviceID)
	}
	return d.update(ctx, `INSERT INTO device_aliases (device_id, alias) VALUES (?, ?)
		ON CONFLICT(device_id) DO UPDATE SET alias = excluded.alias`, deviceID, alias)
}

func (d *DB) UpdateEndpoint(ctx context.Context, deviceID, ip string, port int, seenAt int64) error {
	return d.update(ctx, `UPDATE devices SET last_known_ip = NULLIF(?, ''), last_known_port = NULLIF(?, 0),
		last_seen_at = ? WHERE device_id = ?`, ip, port, seenAt, deviceID)
}

func (d *DB) IsTrusted(ctx context.Context, deviceID string) (bool, error) {
	decode := func(row []any) bool { return TrustLevel(row[0].(string)) == TrustTrusted }
	trusted, err := queryOne(ctx, d, decode, `SELECT trust_level FROM devices WHERE device_id = ?`, deviceID)
	if errors.Is(err, ErrNotFound) {
		return false, nil
	}
	return trusted, err
}
