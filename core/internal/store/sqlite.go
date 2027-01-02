package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	_ "modernc.org/sqlite" // pure Go SQLite driver, registers "sqlite"

	"github.com/vnvr-app/vnvr-desktop/core/internal/model"
)

// migrations are applied in order; index+1 is the schema version. Never edit
// a released migration: append a new one.
var migrations = []string{
	// 1: devices and settings.
	`CREATE TABLE devices (
		id         TEXT PRIMARY KEY,
		name       TEXT NOT NULL,
		host       TEXT NOT NULL,
		port       INTEGER NOT NULL,
		vendor     TEXT NOT NULL,
		rtsp_url   TEXT NOT NULL DEFAULT '',
		info       TEXT NOT NULL,
		channels   TEXT NOT NULL,
		created_at INTEGER NOT NULL
	);
	CREATE TABLE settings (
		key   TEXT PRIMARY KEY,
		value TEXT NOT NULL
	);`,
	// 2: device events (motion, line crossing...), kept 30 days by the app.
	// Times are Unix milliseconds; end_ms is 0 while the event is active.
	`CREATE TABLE events (
		id        INTEGER PRIMARY KEY,
		device_id TEXT NOT NULL REFERENCES devices(id) ON DELETE CASCADE,
		channel   INTEGER NOT NULL,
		kind      TEXT NOT NULL,
		raw       TEXT NOT NULL DEFAULT '',
		start_ms  INTEGER NOT NULL,
		end_ms    INTEGER NOT NULL DEFAULT 0
	);
	CREATE UNIQUE INDEX events_key ON events (device_id, channel, kind, raw, start_ms);
	CREATE INDEX events_start ON events (start_ms);`,
	// 3: where an event came from (device or VNVR's AI) and whether a picture
	// of it is stored.
	`ALTER TABLE events ADD COLUMN source TEXT NOT NULL DEFAULT '';
	ALTER TABLE events ADD COLUMN snapshot INTEGER NOT NULL DEFAULT 0;`,
	// 4: files recorded on this computer (recorder package). path is relative
	// to the recording folder; end_ms grows while the file is being written.
	`CREATE TABLE recordings (
		id        INTEGER PRIMARY KEY,
		device_id TEXT NOT NULL,
		channel   INTEGER NOT NULL,
		stream    TEXT NOT NULL,
		path      TEXT NOT NULL UNIQUE,
		start_ms  INTEGER NOT NULL,
		end_ms    INTEGER NOT NULL,
		size      INTEGER NOT NULL DEFAULT 0
	);
	CREATE INDEX recordings_chan ON recordings (device_id, channel, start_ms);
	CREATE INDEX recordings_start ON recordings (start_ms);`,
	// 5: why a file was recorded: "continuous" or "event" (around events,
	// with a pre-event buffer). Older files were all continuous.
	`ALTER TABLE recordings ADD COLUMN trigger_kind TEXT NOT NULL DEFAULT 'continuous';`,
	// 6: devices paired with this Hub for remote access (hub package).
	// channels is a JSON array of {deviceId, channel}; empty means all.
	`CREATE TABLE hub_clients (
		id         TEXT PRIMARY KEY,
		pub        BLOB NOT NULL,
		name       TEXT NOT NULL,
		platform   TEXT NOT NULL,
		role       TEXT NOT NULL,
		channels   TEXT NOT NULL DEFAULT '[]',
		paired_at  INTEGER NOT NULL,
		last_seen  INTEGER NOT NULL DEFAULT 0
	);`,
	// 7: devices reached through a vendor cloud.
	`ALTER TABLE devices ADD COLUMN link TEXT NOT NULL DEFAULT '';
	ALTER TABLE devices ADD COLUMN cloud_serial TEXT NOT NULL DEFAULT '';`,
	// 8: the audit log (package audit), append-only and hash-chained, and
	// installer handover on hub_clients: access is "" (normal), "installer"
	// (paired while installer mode was on) or "maintenance" (kept by the
	// installer after handover, until expires_at, Unix ms; 0 = no expiry).
	`CREATE TABLE audit_log (
		id         INTEGER PRIMARY KEY,
		ts_ms      INTEGER NOT NULL,
		kind       TEXT NOT NULL,
		actor_kind TEXT NOT NULL,
		actor_id   TEXT NOT NULL DEFAULT '',
		actor_name TEXT NOT NULL DEFAULT '',
		target     TEXT NOT NULL DEFAULT '',
		detail     TEXT NOT NULL DEFAULT '{}',
		prev_hash  TEXT NOT NULL,
		hash       TEXT NOT NULL
	);
	CREATE INDEX audit_ts ON audit_log (ts_ms);
	ALTER TABLE hub_clients ADD COLUMN access TEXT NOT NULL DEFAULT '';
	ALTER TABLE hub_clients ADD COLUMN expires_at INTEGER NOT NULL DEFAULT 0;`,
	// 9: the in-app notification center (notices package). key groups
	// repeats of one condition; params is a JSON object for the UI's text.
	`CREATE TABLE notices (
		id         INTEGER PRIMARY KEY AUTOINCREMENT,
		key        TEXT NOT NULL DEFAULT '',
		kind       TEXT NOT NULL,
		level      TEXT NOT NULL,
		params     TEXT NOT NULL DEFAULT '{}',
		link       TEXT NOT NULL DEFAULT '',
		created_ms INTEGER NOT NULL,
		read       INTEGER NOT NULL DEFAULT 0
	);
	CREATE INDEX notices_created ON notices (created_ms);`,
	// 10: per-camera alert rules. channel 0
	// is the device's default, >= 1 a channel's override; rule is JSON.
	// The single Telegram filter of before becomes rules, but only for
	// users who were receiving alerts (enabled): "all channels" gives every
	// existing device a default rule, a channel list gives those channels a
	// rule each. Anyone else starts with no camera alerting.
	`CREATE TABLE alert_rules (
		device_id TEXT NOT NULL REFERENCES devices(id) ON DELETE CASCADE,
		channel   INTEGER NOT NULL,
		rule      TEXT NOT NULL,
		PRIMARY KEY (device_id, channel)
	);
	CREATE TEMP TABLE old_telegram AS
		SELECT CASE WHEN json_valid(value) THEN value ELSE '{}' END AS v
		FROM settings WHERE key = 'notify.telegram';
	CREATE TEMP TABLE old_rule AS
		SELECT json_object('enabled', json('true'),
			'kinds', json(coalesce(json_extract(v, '$.kinds'), '[]')),
			'source', 'any',
			'cooldownSec', coalesce(json_extract(v, '$.cooldownSec'), 60)) AS rule,
			coalesce(json_extract(v, '$.allChannels'), 0) AS all_channels,
			v
		FROM old_telegram WHERE coalesce(json_extract(v, '$.enabled'), 0) = 1;
	INSERT INTO alert_rules (device_id, channel, rule)
		SELECT d.id, 0, o.rule FROM old_rule o, devices d WHERE o.all_channels = 1;
	INSERT OR IGNORE INTO alert_rules (device_id, channel, rule)
		SELECT json_extract(c.value, '$.deviceId'), json_extract(c.value, '$.channel'), o.rule
		FROM old_rule o, json_each(o.v, '$.channels') c
		WHERE o.all_channels = 0
			AND json_extract(c.value, '$.channel') >= 1
			AND json_extract(c.value, '$.deviceId') IN (SELECT id FROM devices);
	DROP TABLE old_rule;
	DROP TABLE old_telegram;`,
	// 11: AI scans of recordings (package
	// ai/scan). Times are Unix milliseconds. ai_coverage is what has been
	// analysed, so a later search on the same time answers at once.
	`CREATE TABLE ai_appearances (
		id         INTEGER PRIMARY KEY,
		device_id  TEXT NOT NULL REFERENCES devices(id) ON DELETE CASCADE,
		channel    INTEGER NOT NULL,
		kind       TEXT NOT NULL,
		class      TEXT NOT NULL DEFAULT '',
		start      INTEGER NOT NULL,
		end        INTEGER NOT NULL,
		max_count  INTEGER NOT NULL DEFAULT 1,
		score      REAL NOT NULL DEFAULT 0,
		picture    INTEGER NOT NULL DEFAULT 0,
		source     TEXT NOT NULL DEFAULT 'scan'
	);
	CREATE INDEX ai_appearances_time ON ai_appearances (device_id, channel, start);
	CREATE TABLE ai_coverage (
		device_id TEXT NOT NULL REFERENCES devices(id) ON DELETE CASCADE,
		channel   INTEGER NOT NULL,
		start     INTEGER NOT NULL,
		end       INTEGER NOT NULL
	);
	CREATE INDEX ai_coverage_time ON ai_coverage (device_id, channel, start);
	CREATE TABLE ai_jobs (
		id         TEXT PRIMARY KEY,
		params     TEXT NOT NULL,
		state      TEXT NOT NULL,
		error      TEXT NOT NULL DEFAULT '',
		created_at INTEGER NOT NULL,
		ended_at   INTEGER NOT NULL DEFAULT 0
	);
	CREATE TABLE ai_job_chunks (
		job_id    TEXT NOT NULL REFERENCES ai_jobs(id) ON DELETE CASCADE,
		idx       INTEGER NOT NULL,
		device_id TEXT NOT NULL,
		channel   INTEGER NOT NULL,
		start     INTEGER NOT NULL,
		end       INTEGER NOT NULL,
		video_start INTEGER NOT NULL,
		source    TEXT NOT NULL,
		ref       TEXT NOT NULL DEFAULT '',
		priority  INTEGER NOT NULL DEFAULT 0,
		state     TEXT NOT NULL DEFAULT 'pending',
		found     INTEGER NOT NULL DEFAULT 0,
		error     TEXT NOT NULL DEFAULT '',
		PRIMARY KEY (job_id, idx)
	);`,
	// 12: objects, counting lines and counts (package ai/stats). One ai_objects row per person or vehicle that went
	// past (a finished track); ai_counts adds them up by UTC hour so the
	// overview reads 30 days at once. Times are Unix milliseconds, hour_utc
	// Unix seconds of the hour's start. color, color2, confidence and thumb
	// are filled by later streams (S3, S6) without another migration.
	`CREATE TABLE ai_objects (
		id         INTEGER PRIMARY KEY,
		device_id  TEXT NOT NULL REFERENCES devices(id) ON DELETE CASCADE,
		channel    INTEGER NOT NULL,
		kind       TEXT NOT NULL,
		class      TEXT NOT NULL,
		first      INTEGER NOT NULL,
		last       INTEGER NOT NULL,
		dir        TEXT NOT NULL DEFAULT 'pass',
		score      REAL NOT NULL DEFAULT 0,
		color      TEXT NOT NULL DEFAULT '',
		color2     TEXT NOT NULL DEFAULT '',
		confidence TEXT NOT NULL DEFAULT '',
		thumb      INTEGER NOT NULL DEFAULT 0,
		source     TEXT NOT NULL DEFAULT 'live'
	);
	CREATE INDEX ai_objects_time ON ai_objects (device_id, channel, first);
	CREATE TABLE ai_crossings (
		object_id INTEGER NOT NULL REFERENCES ai_objects(id) ON DELETE CASCADE,
		line_id   TEXT NOT NULL,
		dir       TEXT NOT NULL,
		at        INTEGER NOT NULL
	);
	CREATE INDEX ai_crossings_object ON ai_crossings (object_id);
	CREATE TABLE ai_counts (
		device_id TEXT NOT NULL REFERENCES devices(id) ON DELETE CASCADE,
		channel   INTEGER NOT NULL,
		hour_utc  INTEGER NOT NULL,
		class     TEXT NOT NULL,
		dir       TEXT NOT NULL,
		n         INTEGER NOT NULL DEFAULT 0,
		PRIMARY KEY (device_id, channel, hour_utc, class, dir)
	);`,
	// 13: violations found by AI rules (package
	// ai/violations). Each is also an event (kind "violation"); event_id
	// points at it and object_id at the track once it ended (parked
	// vehicles never become objects). detail_json holds the rule's own
	// measurements, so new rule types need no migration. Times are Unix
	// milliseconds; status is new, confirmed or dismissed.
	`CREATE TABLE ai_violations (
		id          INTEGER PRIMARY KEY,
		device_id   TEXT NOT NULL REFERENCES devices(id) ON DELETE CASCADE,
		channel     INTEGER NOT NULL,
		event_id    INTEGER REFERENCES events(id) ON DELETE SET NULL,
		object_id   INTEGER REFERENCES ai_objects(id) ON DELETE SET NULL,
		track_key   INTEGER NOT NULL DEFAULT 0,
		rule_id     TEXT NOT NULL,
		rule_type   TEXT NOT NULL,
		rule_name   TEXT NOT NULL DEFAULT '',
		class       TEXT NOT NULL DEFAULT '',
		start       INTEGER NOT NULL,
		at          INTEGER NOT NULL,
		zone_id     TEXT NOT NULL DEFAULT '',
		detail_json TEXT NOT NULL DEFAULT '{}',
		pictures    INTEGER NOT NULL DEFAULT 0,
		status      TEXT NOT NULL DEFAULT 'new',
		reviewed_by TEXT NOT NULL DEFAULT '',
		reviewed_at INTEGER NOT NULL DEFAULT 0,
		note        TEXT NOT NULL DEFAULT ''
	);
	CREATE INDEX ai_violations_at ON ai_violations (at);
	CREATE INDEX ai_violations_chan ON ai_violations (device_id, channel, at);
	CREATE INDEX ai_violations_track ON ai_violations (device_id, channel, track_key);`,
	// 14: licence plates (package
	// ai/plate). One row per vehicle track whose plate was looked for,
	// read or not (text '' and confidence 'unreadable'), so a search can
	// say a camera did not read plates. alts is JSON [{text, score}];
	// images a bitmask of the pictures kept (1 plate crop, 2 vehicle).
	// Times are Unix milliseconds. IF NOT EXISTS: the number may move when
	// branches merge.
	`CREATE TABLE IF NOT EXISTS ai_plates (
		id         INTEGER PRIMARY KEY,
		object_id  INTEGER REFERENCES ai_objects(id) ON DELETE CASCADE,
		device_id  TEXT NOT NULL REFERENCES devices(id) ON DELETE CASCADE,
		channel    INTEGER NOT NULL,
		class      TEXT NOT NULL DEFAULT '',
		first      INTEGER NOT NULL,
		last       INTEGER NOT NULL,
		text       TEXT NOT NULL DEFAULT '',
		alts       TEXT NOT NULL DEFAULT '[]',
		score      REAL NOT NULL DEFAULT 0,
		confidence TEXT NOT NULL,
		looks      INTEGER NOT NULL DEFAULT 0,
		images     INTEGER NOT NULL DEFAULT 0,
		source     TEXT NOT NULL DEFAULT 'live'
	);
	CREATE INDEX IF NOT EXISTS ai_plates_time ON ai_plates (device_id, channel, first);
	CREATE INDEX IF NOT EXISTS ai_plates_text ON ai_plates (text, first);`,
	// 15: a plate's background colour (package ai/plate colour.go): white,
	// yellow, blue, red, green, black or unknown; '' for plates read
	// before it was measured. What a colour means is the user's plate
	// classes (setting ai.plateClasses), applied when searching.
	`ALTER TABLE ai_plates ADD COLUMN color TEXT NOT NULL DEFAULT ''`,
	// 16: the vehicle log of gates and car parks (package ai/gate): gates with their lane cameras, the fleet's
	// vehicles, and visits (one stay: in, then out).
	`CREATE TABLE IF NOT EXISTS ai_gates (
		id TEXT PRIMARY KEY,
		name TEXT NOT NULL,
		kind TEXT NOT NULL,
		capacity INTEGER NOT NULL DEFAULT 0,
		lanes TEXT NOT NULL DEFAULT '[]',
		alert_unknown INTEGER NOT NULL DEFAULT 0,
		overstay_hours INTEGER NOT NULL DEFAULT 0,
		enabled INTEGER NOT NULL DEFAULT 1,
		created INTEGER NOT NULL,
		updated INTEGER NOT NULL
	);
	CREATE TABLE IF NOT EXISTS ai_vehicles (
		id INTEGER PRIMARY KEY AUTOINCREMENT,
		plate TEXT NOT NULL UNIQUE,
		name TEXT NOT NULL DEFAULT '',
		grp TEXT NOT NULL DEFAULT '',
		note TEXT NOT NULL DEFAULT '',
		created INTEGER NOT NULL
	);
	CREATE TABLE IF NOT EXISTS ai_visits (
		id INTEGER PRIMARY KEY AUTOINCREMENT,
		gate_id TEXT NOT NULL,
		plate TEXT NOT NULL DEFAULT '',
		vehicle_id INTEGER,
		class TEXT NOT NULL DEFAULT '',
		confidence TEXT NOT NULL DEFAULT '',
		in_at INTEGER,
		in_device TEXT NOT NULL DEFAULT '',
		in_channel INTEGER NOT NULL DEFAULT 0,
		in_plate_id INTEGER,
		out_at INTEGER,
		out_device TEXT NOT NULL DEFAULT '',
		out_channel INTEGER NOT NULL DEFAULT 0,
		out_plate_id INTEGER,
		match REAL NOT NULL DEFAULT 0,
		state TEXT NOT NULL,
		note TEXT NOT NULL DEFAULT '',
		closed_by TEXT NOT NULL DEFAULT ''
	);
	CREATE INDEX IF NOT EXISTS ai_visits_state ON ai_visits (gate_id, state);
	CREATE INDEX IF NOT EXISTS ai_visits_in ON ai_visits (gate_id, in_at);
	CREATE INDEX IF NOT EXISTS ai_visits_out ON ai_visits (gate_id, out_at);`,
	// 17: a gate's webhook to another program, JSON (package ai/gate
	// webhook.go); '' when none.
	`ALTER TABLE ai_gates ADD COLUMN webhook TEXT NOT NULL DEFAULT ''`,
	// 18: camera groups (user-made, like a recorder made of separate
	// cameras). Numbered 12 on main before the AI migrations merged; not in a
	// release then. group_id '' is a camera on its own. A device with one
	// channel shows that channel under its own name.
	`CREATE TABLE device_groups (
		id         TEXT PRIMARY KEY,
		name       TEXT NOT NULL,
		created_at INTEGER NOT NULL
	);
	ALTER TABLE devices ADD COLUMN group_id TEXT NOT NULL DEFAULT '';
	UPDATE devices SET channels = json_set(channels, '$[0].name', name)
		WHERE json_valid(channels) AND json_array_length(channels) = 1;`,
	// 19: enrolled people and when each was seen (package ai/people). vector and picture are sealed with a key kept
	// in the vault; model names the face model a vector was made with.
	// status is sure, review, right or wrong. Times are Unix milliseconds.
	`CREATE TABLE ai_people (
		id         TEXT PRIMARY KEY,
		name       TEXT NOT NULL,
		consent_by TEXT NOT NULL,
		created_at INTEGER NOT NULL
	);
	CREATE TABLE ai_faces (
		id         INTEGER PRIMARY KEY,
		person_id  TEXT NOT NULL REFERENCES ai_people(id) ON DELETE CASCADE,
		model      TEXT NOT NULL,
		vector     BLOB NOT NULL,
		picture    BLOB NOT NULL,
		created_at INTEGER NOT NULL
	);
	CREATE INDEX ai_faces_person ON ai_faces (person_id);
	CREATE TABLE ai_person_seen (
		id        INTEGER PRIMARY KEY,
		person_id TEXT NOT NULL REFERENCES ai_people(id) ON DELETE CASCADE,
		device_id TEXT NOT NULL REFERENCES devices(id) ON DELETE CASCADE,
		channel   INTEGER NOT NULL,
		at        INTEGER NOT NULL,
		last      INTEGER NOT NULL,
		status    TEXT NOT NULL,
		score     REAL NOT NULL DEFAULT 0,
		picture   BLOB
	);
	CREATE INDEX ai_person_seen_person ON ai_person_seen (person_id, last);
	CREATE INDEX ai_person_seen_status ON ai_person_seen (status, last);`,
	// 20: who was recognised in which event, and what to do when somebody is
	// seen (JSON people.Actions; '' nothing), last done at told. A face with
	// wrong set is one the user said is not the person.
	`CREATE TABLE ai_event_people (
		event_id  INTEGER NOT NULL REFERENCES events(id) ON DELETE CASCADE,
		person_id TEXT NOT NULL REFERENCES ai_people(id) ON DELETE CASCADE,
		PRIMARY KEY (event_id, person_id)
	);
	ALTER TABLE ai_faces ADD COLUMN wrong INTEGER NOT NULL DEFAULT 0;
	ALTER TABLE ai_people ADD COLUMN actions TEXT NOT NULL DEFAULT '';
	ALTER TABLE ai_people ADD COLUMN told INTEGER NOT NULL DEFAULT 0;
	INSERT OR IGNORE INTO ai_event_people (event_id, person_id)
		SELECT e.id, s.person_id FROM ai_person_seen s JOIN events e ON e.device_id = s.device_id AND e.channel = s.channel
			AND e.kind = 'person' AND e.source = 'ai' AND e.start_ms <= s.at + 3000 AND (e.end_ms = 0 OR e.end_ms >= s.at - 3000)
		WHERE s.status IN ('sure', 'right');`,
	// 21: a Dahua recorder's "camera dropped off" was stored as "other".
	`UPDATE OR IGNORE events SET kind = 'videoloss' WHERE kind = 'other' AND raw = 'NetMonitorAbort';`,
	// 21: scans that read plates have their own coverage, and a plate found
	// in an old recording is kept from the day it was found.
	`ALTER TABLE ai_coverage ADD COLUMN plates INTEGER NOT NULL DEFAULT 0;
	ALTER TABLE ai_plates ADD COLUMN added INTEGER NOT NULL DEFAULT 0`,
	// 23: corrections of the in/out counts made by hand. They are kept
	// apart from ai_counts, so they can be taken back. at is Unix seconds,
	// grp "vehicle" or "person".
	`CREATE TABLE ai_count_adjust (
		device_id TEXT NOT NULL REFERENCES devices(id) ON DELETE CASCADE,
		channel   INTEGER NOT NULL,
		at        INTEGER NOT NULL,
		grp       TEXT NOT NULL,
		n_in      INTEGER NOT NULL,
		n_out     INTEGER NOT NULL
	);
	CREATE INDEX ai_count_adjust_time ON ai_count_adjust (device_id, channel, at);`,
	// 24: the detections column looks up plates and violations by object, up
	// to twice a second (OfObjects in ai/plate and ai/violations). Without
	// these each lookup read the whole table.
	`CREATE INDEX ai_plates_object ON ai_plates (object_id);
	CREATE INDEX ai_violations_object ON ai_violations (object_id);`,
	// 25: channels of recorders in camera groups. A channel stays in its
	// recorder and may be in several groups; a separate camera is still in
	// one, named by devices.group_id.
	`CREATE TABLE device_group_channels (
		group_id  TEXT NOT NULL,
		device_id TEXT NOT NULL,
		channel   INTEGER NOT NULL,
		pos       INTEGER NOT NULL,
		PRIMARY KEY (group_id, device_id, channel)
	) WITHOUT ROWID;
	CREATE INDEX device_group_channels_device ON device_group_channels (device_id);`,
	// 26: the plate log lists and counts the plates of every camera by time
	// (Log in ai/plate).
	`CREATE INDEX IF NOT EXISTS ai_plates_first ON ai_plates (first, text)`,
	// 27: when devices, cameras and recording were lost (package outage). No
	// foreign key: the history outlives a removed device. Times are Unix
	// milliseconds, end_ms 0 while it lasts.
	`CREATE TABLE outages (
		id        INTEGER PRIMARY KEY AUTOINCREMENT,
		kind      TEXT NOT NULL,
		device_id TEXT NOT NULL DEFAULT '',
		channel   INTEGER NOT NULL DEFAULT 0,
		device    TEXT NOT NULL DEFAULT '',
		camera    TEXT NOT NULL DEFAULT '',
		cameras   INTEGER NOT NULL DEFAULT 0,
		start_ms  INTEGER NOT NULL,
		end_ms    INTEGER NOT NULL DEFAULT 0,
		reason    TEXT NOT NULL DEFAULT '',
		muted     INTEGER NOT NULL DEFAULT 0,
		noticed   INTEGER NOT NULL DEFAULT 0,
		sent      INTEGER NOT NULL DEFAULT 0
	);
	CREATE INDEX outages_start ON outages (start_ms);`,
	// 28: clips and recordings sent to the user's own storage (package
	// offsite): what waits, and what is there. install is the installation
	// that made the file; only its own files are ever deleted. Numbers are
	// never used again: files on this computer are named after them.
	`CREATE TABLE offsite_files (
		id         INTEGER PRIMARY KEY AUTOINCREMENT,
		install    TEXT NOT NULL,
		target     TEXT NOT NULL,
		kind       TEXT NOT NULL,
		device_id  TEXT NOT NULL,
		channel    INTEGER NOT NULL,
		camera     TEXT NOT NULL,
		label      TEXT NOT NULL,
		start_ms   INTEGER NOT NULL,
		end_ms     INTEGER NOT NULL,
		state      TEXT NOT NULL,
		path       TEXT NOT NULL DEFAULT '',
		remote_id  TEXT NOT NULL DEFAULT '',
		size       INTEGER NOT NULL DEFAULT 0,
		encrypted  INTEGER NOT NULL DEFAULT 0,
		tries      INTEGER NOT NULL DEFAULT 0,
		retry_ms   INTEGER NOT NULL DEFAULT 0,
		sent_ms    INTEGER NOT NULL DEFAULT 0,
		error      TEXT NOT NULL DEFAULT ''
	);
	CREATE INDEX offsite_files_state ON offsite_files (state, kind, start_ms);
	CREATE INDEX offsite_files_start ON offsite_files (start_ms);
	CREATE INDEX offsite_files_path ON offsite_files (target, path);
	CREATE UNIQUE INDEX offsite_files_one ON offsite_files (install, target, kind, device_id, channel, start_ms) WHERE device_id <> '';`,
	// 29: devices whose own events the user turned off. Devices from before
	// keep theirs.
	`ALTER TABLE devices ADD COLUMN events_off INTEGER NOT NULL DEFAULT 0;`,
}

// SQLite is a Store backed by a SQLite file.
type SQLite struct {
	seal *sealer // encrypts some settings (seal.go); nil: none
	db   *sql.DB
}

var _ Store = (*SQLite)(nil)

// OpenSQLite opens (creating if needed) the database at path and migrates it.
// Use ":memory:" for tests.
func OpenSQLite(ctx context.Context, path string) (*SQLite, error) {
	dsn := path + "?_pragma=busy_timeout(5000)&_pragma=foreign_keys(1)&_pragma=journal_mode(WAL)&_txlock=immediate"
	if path == ":memory:" {
		dsn = "file::memory:?_pragma=foreign_keys(1)"
	}
	db, err := sql.Open("sqlite", dsn)
	if err != nil {
		return nil, err
	}
	// One writer at a time avoids SQLITE_BUSY; reads are fast enough for v0.1.
	db.SetMaxOpenConns(1)
	s := &SQLite{db: db}
	if err := s.migrate(ctx); err != nil {
		db.Close()
		return nil, err
	}
	return s, nil
}

// LatestSchema is the schema version this build migrates to.
func LatestSchema() int { return len(migrations) }

// SchemaVersion returns the applied migration count.
func (s *SQLite) SchemaVersion(ctx context.Context) (int, error) {
	var v int
	err := s.db.QueryRowContext(ctx, `PRAGMA user_version`).Scan(&v)
	return v, err
}

func (s *SQLite) migrate(ctx context.Context) error {
	return s.migrateTo(ctx, len(migrations))
}

// migrateTo applies migrations up to version to (tests start from an
// older schema this way).
func (s *SQLite) migrateTo(ctx context.Context, to int) error {
	cur, err := s.SchemaVersion(ctx)
	if err != nil {
		return err
	}
	if cur > len(migrations) {
		return fmt.Errorf("database schema %d is newer than this vnvr-core (%d)", cur, len(migrations))
	}
	for v := cur; v < to; v++ {
		tx, err := s.db.BeginTx(ctx, nil)
		if err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, migrations[v]); err != nil {
			tx.Rollback()
			return fmt.Errorf("migration %d: %w", v+1, err)
		}
		if _, err := tx.ExecContext(ctx, fmt.Sprintf(`PRAGMA user_version = %d`, v+1)); err != nil {
			tx.Rollback()
			return err
		}
		if err := tx.Commit(); err != nil {
			return err
		}
	}
	return nil
}

const deviceCols = `id, name, host, port, vendor, rtsp_url, info, channels, link, cloud_serial, group_id, events_off`

type scanner interface{ Scan(...any) error }

func scanDevice(r scanner) (*model.Device, error) {
	var d model.Device
	var vendor, info, channels, link string
	if err := r.Scan(&d.ID, &d.Name, &d.Host, &d.Port, &vendor, &d.RTSPURL, &info, &channels, &link, &d.CloudSerial, &d.GroupID, &d.EventsOff); err != nil {
		return nil, err
	}
	if err := json.Unmarshal([]byte(info), &d.Info); err != nil {
		return nil, fmt.Errorf("device %s: info: %w", d.ID, err)
	}
	if err := json.Unmarshal([]byte(channels), &d.Channels); err != nil {
		return nil, fmt.Errorf("device %s: channels: %w", d.ID, err)
	}
	if d.Channels == nil {
		d.Channels = []model.Channel{}
	}
	d.Info.Vendor = model.Vendor(vendor)
	d.Link = model.Link(link)
	return &d, nil
}

func (s *SQLite) ListDevices(ctx context.Context) ([]model.Device, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT `+deviceCols+` FROM devices ORDER BY created_at, rowid`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []model.Device{}
	for rows.Next() {
		d, err := scanDevice(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, *d)
	}
	return out, rows.Err()
}

func (s *SQLite) GetDevice(ctx context.Context, id string) (*model.Device, error) {
	d, err := scanDevice(s.db.QueryRowContext(ctx, `SELECT `+deviceCols+` FROM devices WHERE id = ?`, id))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	return d, err
}

// PutDevice inserts or replaces a device, keeping its original position in the list.
// EventsOff of a device already stored is left as it is: callers hold a copy
// read before asking the device, and the user may have changed it meanwhile.
func (s *SQLite) PutDevice(ctx context.Context, d model.Device) error {
	if d.ID == "" {
		return errors.New("device id is empty")
	}
	info, err := json.Marshal(d.Info)
	if err != nil {
		return err
	}
	if d.Channels == nil {
		d.Channels = []model.Channel{}
	}
	channels, err := json.Marshal(d.Channels)
	if err != nil {
		return err
	}
	_, err = s.db.ExecContext(ctx, `INSERT INTO devices (`+deviceCols+`, created_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
		ON CONFLICT(id) DO UPDATE SET name=excluded.name, host=excluded.host, port=excluded.port,
			vendor=excluded.vendor, rtsp_url=excluded.rtsp_url, info=excluded.info, channels=excluded.channels,
			link=excluded.link, cloud_serial=excluded.cloud_serial, group_id=excluded.group_id`,
		d.ID, d.Name, d.Host, d.Port, string(d.Info.Vendor), d.RTSPURL, string(info), string(channels),
		string(d.Link), d.CloudSerial, d.GroupID, d.EventsOff, time.Now().UnixNano())
	return err
}

func (s *SQLite) SetDeviceEventsOff(ctx context.Context, id string, off bool) error {
	res, err := s.db.ExecContext(ctx, `UPDATE devices SET events_off = ? WHERE id = ?`, off, id)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	return nil
}

func (s *SQLite) DeleteDevice(ctx context.Context, id string) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	res, err := tx.ExecContext(ctx, `DELETE FROM devices WHERE id = ?`, id)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	if _, err := tx.ExecContext(ctx, `DELETE FROM device_group_channels WHERE device_id = ?`, id); err != nil {
		return err
	}
	return tx.Commit()
}

func (s *SQLite) GetSetting(ctx context.Context, key string) (string, error) {
	var v string
	err := s.db.QueryRowContext(ctx, `SELECT value FROM settings WHERE key = ?`, key).Scan(&v)
	if errors.Is(err, sql.ErrNoRows) {
		return "", ErrNotFound
	}
	if err != nil {
		return "", err
	}
	return s.unsealed(key, v)
}

func (s *SQLite) SetSetting(ctx context.Context, key, value string) error {
	value, err := s.sealed(key, value)
	if err != nil {
		return err
	}
	_, err = s.db.ExecContext(ctx, `INSERT INTO settings (key, value) VALUES (?, ?)
		ON CONFLICT(key) DO UPDATE SET value=excluded.value`, key, value)
	return err
}

func (s *SQLite) Close() error {
	// sql.DB does not wait for a statement under way, which would keep the
	// file open. Holding the only connection means that none is.
	ctx, cancel := context.WithTimeout(context.Background(), closeWait)
	defer cancel()
	c, err := s.db.Conn(ctx)
	if err != nil {
		return s.db.Close()
	}
	err = s.db.Close()
	if cerr := c.Close(); err == nil {
		err = cerr
	}
	return err
}

// closeWait is the longest Close waits for a statement.
const closeWait = 3 * time.Second

func ms(t time.Time) int64 {
	if t.IsZero() {
		return 0
	}
	return t.UnixMilli()
}

func fromMS(v int64) time.Time {
	if v == 0 {
		return time.Time{}
	}
	return time.UnixMilli(v).UTC()
}

func (s *SQLite) PutEvent(ctx context.Context, e model.Event) (model.Event, error) {
	if e.DeviceID == "" || e.Start.IsZero() {
		return e, errors.New("event needs a device and a start")
	}
	var snap int
	err := s.db.QueryRowContext(ctx, `INSERT INTO events (device_id, channel, kind, raw, start_ms, end_ms, source)
		VALUES (?, ?, ?, ?, ?, ?, ?)
		ON CONFLICT(device_id, channel, kind, raw, start_ms) DO UPDATE SET end_ms = excluded.end_ms
		RETURNING id, snapshot`,
		e.DeviceID, e.Channel, string(e.Kind), e.Raw, ms(e.Start), ms(e.End), e.Source).Scan(&e.ID, &snap)
	e.Snapshot = snap != 0
	e.Start, e.End = fromMS(ms(e.Start)), fromMS(ms(e.End))
	return e, err
}

func (s *SQLite) ListEvents(ctx context.Context, q EventQuery) ([]model.Event, error) {
	where, args := "1 = 1", []any{}
	if q.DeviceID != "" {
		where += " AND device_id = ?"
		args = append(args, q.DeviceID)
	}
	if q.Channel != 0 {
		where += " AND channel = ?"
		args = append(args, q.Channel)
	}
	if q.Kind != "" {
		where += " AND kind = ?"
		args = append(args, string(q.Kind))
	}
	switch q.Source {
	case "":
	case "device":
		where += " AND source = ''"
	default:
		where += " AND source = ?"
		args = append(args, q.Source)
	}
	if !q.From.IsZero() {
		where += " AND start_ms >= ?"
		args = append(args, q.From.UnixMilli())
	}
	if !q.To.IsZero() {
		where += " AND start_ms < ?"
		args = append(args, q.To.UnixMilli())
	}
	limit := ""
	if q.Limit > 0 {
		limit = fmt.Sprintf(" LIMIT %d", q.Limit)
	}
	rows, err := s.db.QueryContext(ctx, `SELECT id, device_id, channel, kind, raw, start_ms, end_ms, source, snapshot FROM events
		WHERE `+where+` ORDER BY start_ms DESC, id DESC`+limit, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []model.Event{}
	for rows.Next() {
		var e model.Event
		var kind string
		var start, end int64
		var snap int
		if err := rows.Scan(&e.ID, &e.DeviceID, &e.Channel, &kind, &e.Raw, &start, &end, &e.Source, &snap); err != nil {
			return nil, err
		}
		e.Snapshot = snap != 0
		e.Kind, e.Start, e.End = model.EventKind(kind), fromMS(start), fromMS(end)
		out = append(out, e)
	}
	return out, rows.Err()
}

func (s *SQLite) DeleteEventsBefore(ctx context.Context, t time.Time) (int64, error) {
	res, err := s.db.ExecContext(ctx, `DELETE FROM events WHERE start_ms < ?`, t.UnixMilli())
	if err != nil {
		return 0, err
	}
	return res.RowsAffected()
}

func (s *SQLite) SetEventSnapshot(ctx context.Context, id int64) error {
	_, err := s.db.ExecContext(ctx, `UPDATE events SET snapshot = 1 WHERE id = ?`, id)
	return err
}

func (s *SQLite) GetEvent(ctx context.Context, id int64) (model.Event, error) {
	var e model.Event
	var kind string
	var start, end int64
	var snap int
	err := s.db.QueryRowContext(ctx, `SELECT id, device_id, channel, kind, raw, start_ms, end_ms, source, snapshot FROM events WHERE id = ?`, id).
		Scan(&e.ID, &e.DeviceID, &e.Channel, &kind, &e.Raw, &start, &end, &e.Source, &snap)
	if errors.Is(err, sql.ErrNoRows) {
		return e, ErrNotFound
	}
	e.Kind, e.Start, e.End, e.Snapshot = model.EventKind(kind), fromMS(start), fromMS(end), snap != 0
	return e, err
}

func (s *SQLite) EndDeviceEvents(ctx context.Context, deviceID string, t time.Time) ([]int64, error) {
	rows, err := s.db.QueryContext(ctx, `UPDATE events SET end_ms = max(start_ms, ?)
		WHERE device_id = ? AND source <> ? AND end_ms = 0 RETURNING id`, t.UnixMilli(), deviceID, model.SourceAI)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var ids []int64
	for rows.Next() {
		var id int64
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		ids = append(ids, id)
	}
	return ids, rows.Err()
}

func (s *SQLite) EndOpenEvents(ctx context.Context, t time.Time) error {
	_, err := s.db.ExecContext(ctx, `UPDATE events SET end_ms = max(start_ms, ?) WHERE end_ms = 0`, t.UnixMilli())
	return err
}

// ---- recordings (store.Recordings) ----

func (s *SQLite) AddRecording(ctx context.Context, r Recording) (int64, error) {
	if r.DeviceID == "" || r.Path == "" || r.Start.IsZero() {
		return 0, errors.New("recording needs a device, a path and a start")
	}
	var id int64
	if r.Trigger == "" {
		r.Trigger = "continuous"
	}
	err := s.db.QueryRowContext(ctx, `INSERT INTO recordings (device_id, channel, stream, path, start_ms, end_ms, size, trigger_kind)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?) RETURNING id`,
		r.DeviceID, r.Channel, r.Stream, r.Path, ms(r.Start), max(ms(r.End), ms(r.Start)), r.Size, r.Trigger).Scan(&id)
	return id, err
}

func (s *SQLite) UpdateRecording(ctx context.Context, id int64, end time.Time, size int64) error {
	_, err := s.db.ExecContext(ctx, `UPDATE recordings SET end_ms = MAX(end_ms, ?), size = ? WHERE id = ?`, ms(end), size, id)
	return err
}

func (s *SQLite) ListRecordings(ctx context.Context, q RecordingQuery) ([]Recording, error) {
	where, args := "1 = 1", []any{}
	if q.DeviceID != "" {
		where += " AND device_id = ?"
		args = append(args, q.DeviceID)
	}
	if q.Channel != 0 {
		where += " AND channel = ?"
		args = append(args, q.Channel)
	}
	if !q.From.IsZero() {
		where += " AND end_ms > ?"
		args = append(args, q.From.UnixMilli())
	}
	if !q.To.IsZero() {
		where += " AND start_ms < ?"
		args = append(args, q.To.UnixMilli())
	}
	if q.Under != "" {
		where += " AND substr(path, 1, length(?)) = ?"
		args = append(args, q.Under, q.Under)
	}
	order := "start_ms ASC, id ASC"
	if q.OldestFirst {
		order = "start_ms ASC, id ASC"
	}
	limit := ""
	if q.Limit > 0 {
		limit = fmt.Sprintf(" LIMIT %d", q.Limit)
	}
	rows, err := s.db.QueryContext(ctx, `SELECT id, device_id, channel, stream, path, start_ms, end_ms, size, trigger_kind FROM recordings
		WHERE `+where+` ORDER BY `+order+limit, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Recording{}
	for rows.Next() {
		var r Recording
		var start, end int64
		if err := rows.Scan(&r.ID, &r.DeviceID, &r.Channel, &r.Stream, &r.Path, &start, &end, &r.Size, &r.Trigger); err != nil {
			return nil, err
		}
		r.Start, r.End = fromMS(start), fromMS(end)
		out = append(out, r)
	}
	return out, rows.Err()
}

func (s *SQLite) GetRecording(ctx context.Context, id int64) (Recording, error) {
	var r Recording
	var start, end int64
	err := s.db.QueryRowContext(ctx, `SELECT id, device_id, channel, stream, path, start_ms, end_ms, size, trigger_kind FROM recordings WHERE id = ?`, id).
		Scan(&r.ID, &r.DeviceID, &r.Channel, &r.Stream, &r.Path, &start, &end, &r.Size, &r.Trigger)
	if errors.Is(err, sql.ErrNoRows) {
		return r, ErrNotFound
	}
	r.Start, r.End = fromMS(start), fromMS(end)
	return r, err
}

func (s *SQLite) DeleteRecording(ctx context.Context, id int64) error {
	_, err := s.db.ExecContext(ctx, `DELETE FROM recordings WHERE id = ?`, id)
	return err
}

func (s *SQLite) RecordingsSize(ctx context.Context) (int64, error) {
	var n sql.NullInt64
	err := s.db.QueryRowContext(ctx, `SELECT SUM(size) FROM recordings`).Scan(&n)
	return n.Int64, err
}

// AlertRule is one stored alert rule (package alerts reads Rule).
type AlertRule struct {
	DeviceID string
	Channel  int // 0: the device's default
	Rule     string
}

// ListAlertRules returns every rule, by device then channel.
func (s *SQLite) ListAlertRules(ctx context.Context) ([]AlertRule, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT device_id, channel, rule FROM alert_rules ORDER BY device_id, channel`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []AlertRule{}
	for rows.Next() {
		var r AlertRule
		if err := rows.Scan(&r.DeviceID, &r.Channel, &r.Rule); err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

// PutAlertRule inserts or replaces a rule. The device must exist.
func (s *SQLite) PutAlertRule(ctx context.Context, r AlertRule) error {
	_, err := s.db.ExecContext(ctx, `INSERT INTO alert_rules (device_id, channel, rule) VALUES (?, ?, ?)
		ON CONFLICT(device_id, channel) DO UPDATE SET rule = excluded.rule`, r.DeviceID, r.Channel, r.Rule)
	return err
}

// DeleteAlertRule removes a rule; a missing one is not an error.
func (s *SQLite) DeleteAlertRule(ctx context.Context, deviceID string, channel int) error {
	_, err := s.db.ExecContext(ctx, `DELETE FROM alert_rules WHERE device_id = ? AND channel = ?`, deviceID, channel)
	return err
}
