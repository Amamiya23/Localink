package storage

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"localink/internal/platform"
)

func defaultSettings() map[string]json.RawMessage {
	thumbLimit := json.RawMessage(`200`)
	if platform.CurrentDeviceType() == "mobile" {
		thumbLimit = json.RawMessage(`100`)
	}
	name, _ := json.Marshal(platform.DefaultDisplayName())
	receiveDir, _ := json.Marshal(platform.DefaultReceiveDir())
	return map[string]json.RawMessage{
		"device.display_name":                 name,
		"ui.theme":                            json.RawMessage(`"system"`),
		"desktop.launch_at_login":             json.RawMessage(`false`),
		"desktop.close_to_tray":               json.RawMessage(`true`),
		"desktop.auto_check_updates":          json.RawMessage(`true`),
		"desktop.sidebar_material":            json.RawMessage(`"system"`),
		"storage.receive_dir":                 receiveDir,
		"storage.thumb_cache_limit_mb":        thumbLimit,
		"storage.safety_valve_min_free_gb":    json.RawMessage(`5`),
		"storage.safety_valve_max_file_gb":    json.RawMessage(`0`),
		"mobile.auto_check_updates":           json.RawMessage(`true`),
		"mobile.media_save_to_album":          json.RawMessage(`true`),
		"mobile.lazy_pull_threshold_mb":       json.RawMessage(`20`),
		"mobile.dock_material":                json.RawMessage(`"liquid"`),
		"network.stealth_mode":                json.RawMessage(`false`),
		"network.stealth_allow_trusted_probe": json.RawMessage(`false`),
		"network.prefer_physical_nic":         json.RawMessage(`true`),
		"network.listen_port":                 json.RawMessage(`53318`),
	}
}

func (d *DB) GetSetting(ctx context.Context, key string) (json.RawMessage, error) {
	decode := func(row []any) json.RawMessage { return json.RawMessage(row[0].(string)) }
	value, err := queryOne(ctx, d, decode, `SELECT value_json FROM app_settings WHERE key = ?`, key)
	if errors.Is(err, ErrNotFound) {
		if fallback, ok := defaultSettings()[key]; ok {
			return fallback, nil
		}
	}
	return value, err
}

func (d *DB) SetSetting(ctx context.Context, key string, value any) error {
	data, err := json.Marshal(value)
	if err != nil {
		return fmt.Errorf("encode setting %q: %w", key, err)
	}
	return d.update(ctx, `INSERT INTO app_settings (key, value_json, updated_at) VALUES (?, ?, ?)
		ON CONFLICT(key) DO UPDATE SET value_json = excluded.value_json, updated_at = excluded.updated_at`,
		key, string(data), time.Now().UnixMilli())
}

func (d *DB) LoadSettings(ctx context.Context) (map[string]json.RawMessage, error) {
	return d.LoadSettingsWithDefaults(ctx, nil)
}

func (d *DB) LoadSettingsWithDefaults(ctx context.Context, overrides map[string]json.RawMessage) (map[string]json.RawMessage, error) {
	rows, err := d.conn.Query(ctx, `SELECT key, value_json FROM app_settings`)
	if err != nil {
		return nil, err
	}
	settings := defaultSettings()
	for key, value := range overrides {
		settings[key] = value
	}
	for _, row := range rows.Values {
		settings[row[0].(string)] = json.RawMessage(row[1].(string))
	}
	return settings, nil
}
