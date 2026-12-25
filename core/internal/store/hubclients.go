package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"time"
)

// HubClient is a device paired with this Hub (docs/reference/hub-protocol.md).
type HubClient struct {
	ID       string // proto.ID(Pub)
	Pub      []byte // Ed25519 public key
	Name     string
	Platform string
	Role     string
	Channels []HubChan // empty: every channel
	PairedAt time.Time
	LastSeen time.Time // zero: never connected
	// Access is AccessNormal, AccessInstaller or AccessMaintenance.
	Access string
	// ExpiresAt ends the pairing (maintenance access); zero: never.
	ExpiresAt time.Time
}

// Access kinds of a paired client (installer handover).
const (
	AccessNormal      = ""
	AccessInstaller   = "installer"   // paired while installer mode was on
	AccessMaintenance = "maintenance" // the installer's access after handover
)

// Expired reports whether the client's access has ended at now.
func (c HubClient) Expired(now time.Time) bool {
	return !c.ExpiresAt.IsZero() && !now.Before(c.ExpiresAt)
}

// HubChan is one channel in a client's ACL.
type HubChan struct {
	DeviceID string `json:"deviceId"`
	Channel  int    `json:"channel"`
}

// HubClients keeps paired clients (SQLite has it).
type HubClients interface {
	PutHubClient(ctx context.Context, c HubClient) error
	GetHubClient(ctx context.Context, id string) (HubClient, error)
	ListHubClients(ctx context.Context) ([]HubClient, error)
	DeleteHubClient(ctx context.Context, id string) error
	TouchHubClient(ctx context.Context, id string, t time.Time) error
}

var _ HubClients = (*SQLite)(nil)

const hubClientCols = `id, pub, name, platform, role, channels, paired_at, last_seen, access, expires_at`

// PutHubClient inserts or replaces a client.
func (s *SQLite) PutHubClient(ctx context.Context, c HubClient) error {
	ch := c.Channels
	if ch == nil {
		ch = []HubChan{}
	}
	cj, err := json.Marshal(ch)
	if err != nil {
		return err
	}
	var seen int64
	if !c.LastSeen.IsZero() {
		seen = c.LastSeen.UnixMilli()
	}
	var exp int64
	if !c.ExpiresAt.IsZero() {
		exp = c.ExpiresAt.UnixMilli()
	}
	_, err = s.db.ExecContext(ctx, `INSERT OR REPLACE INTO hub_clients (`+hubClientCols+`) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		c.ID, c.Pub, c.Name, c.Platform, c.Role, string(cj), c.PairedAt.UnixMilli(), seen, c.Access, exp)
	return err
}

func scanHubClient(r interface{ Scan(...any) error }) (HubClient, error) {
	var c HubClient
	var cj string
	var paired, seen, exp int64
	if err := r.Scan(&c.ID, &c.Pub, &c.Name, &c.Platform, &c.Role, &cj, &paired, &seen, &c.Access, &exp); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return c, ErrNotFound
		}
		return c, err
	}
	if err := json.Unmarshal([]byte(cj), &c.Channels); err != nil {
		return c, err
	}
	c.PairedAt = time.UnixMilli(paired)
	if seen > 0 {
		c.LastSeen = time.UnixMilli(seen)
	}
	if exp > 0 {
		c.ExpiresAt = time.UnixMilli(exp)
	}
	return c, nil
}

// GetHubClient returns one client or ErrNotFound.
func (s *SQLite) GetHubClient(ctx context.Context, id string) (HubClient, error) {
	return scanHubClient(s.db.QueryRowContext(ctx, `SELECT `+hubClientCols+` FROM hub_clients WHERE id = ?`, id))
}

// ListHubClients returns every client, oldest pairing first.
func (s *SQLite) ListHubClients(ctx context.Context) ([]HubClient, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT `+hubClientCols+` FROM hub_clients ORDER BY paired_at, id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []HubClient
	for rows.Next() {
		c, err := scanHubClient(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, c)
	}
	return out, rows.Err()
}

// DeleteHubClient removes a client; ErrNotFound if it was not there.
func (s *SQLite) DeleteHubClient(ctx context.Context, id string) error {
	res, err := s.db.ExecContext(ctx, `DELETE FROM hub_clients WHERE id = ?`, id)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	return nil
}

// TouchHubClient sets when the client last connected.
func (s *SQLite) TouchHubClient(ctx context.Context, id string, t time.Time) error {
	_, err := s.db.ExecContext(ctx, `UPDATE hub_clients SET last_seen = ? WHERE id = ?`, t.UnixMilli(), id)
	return err
}
