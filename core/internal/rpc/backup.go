package rpc

import (
	"github.com/vnvr-app/vnvr-desktop/core/internal/backup"
	"github.com/vnvr-app/vnvr-desktop/core/internal/backup/remote"
)

// Scheduled backups to a folder the user picks.
// Local only: a paired device never reaches these.
const (
	MethodBackupGet     = "backup.get"
	MethodBackupSet     = "backup.set"
	MethodBackupRun     = "backup.run"
	MethodBackupInspect = "backup.inspect"
	MethodBackupRestore = "backup.restore"
	// Connections to the user's own storage.
	MethodBackupConnect    = "backup.connect"
	MethodBackupDisconnect = "backup.disconnect"
	MethodBackupFiles      = "backup.remoteFiles"
	MethodBackupFetch      = "backup.fetch"
	// NotifyBackupSignInFail carries a BackupSignInFail.
	NotifyBackupSignInFail = "backup.signInFailed"
	// NotifyBackup carries a BackupInfo when a backup starts or ends.
	NotifyBackup = "backup.status"
)

// BackupInfo is the setup, its state, and what the UI offers.
type BackupInfo struct {
	Config        backup.Config `json:"config"`
	HasPassphrase bool          `json:"hasPassphrase"`
	Status        backup.Status `json:"status"`
	// Kind is the drive of the chosen folder ("google-drive", …; "" for a
	// plain folder).
	Kind      string            `json:"kind"`
	Locations []backup.Location `json:"locations"`
	// Clouds are the storages VNVR can send to itself.
	Clouds []backup.Cloud      `json:"clouds"`
	Files  []backup.BackupFile `json:"files"`
	// Pending: a restore waits for the next start.
	Pending *backup.Pending `json:"pending,omitempty"`
	// Restored: the restore applied at this start, if any.
	Restored *backup.Applied `json:"restored,omitempty"`
	Machine  string          `json:"machine"`
}

// BackupSetParams saves the setup; Passphrase nil keeps the saved one.
type BackupSetParams struct {
	Config     backup.Config `json:"config"`
	Passphrase *string       `json:"passphrase,omitempty"`
}

// BackupFileParams names a backup file and its passphrase.
type BackupFileParams struct {
	Path       string `json:"path"`
	Passphrase string `json:"passphrase"`
}

// BackupInspectResult describes a backup before a restore.
type BackupInspectResult struct {
	Manifest backup.Manifest `json:"manifest"`
	Size     int64           `json:"size"`
	// Newer: made by a newer VNVR; this one cannot restore it.
	Newer bool `json:"newer,omitempty"`
}

// BackupRestoreResult: the restore is staged; the core restarts to apply it.
type BackupRestoreResult struct {
	Pending backup.Pending `json:"pending"`
}

// BackupConnectParams names a storage to connect. The fields after Kind are
// for WebDAV and S3; Vietnamese is the language of the sign-in's last page.
type BackupConnectParams struct {
	Kind       remote.Kind `json:"kind"`
	Vietnamese bool        `json:"vietnamese,omitempty"`
	remote.Params
}

// BackupConnectResult has the page to open for a sign-in; empty when the
// connection is already made.
type BackupConnectResult struct {
	URL  string     `json:"url,omitempty"`
	Info BackupInfo `json:"info"`
}

// BackupRemoteParams names a storage and, for a fetch, one of its files.
type BackupRemoteParams struct {
	Kind remote.Kind `json:"kind"`
	ID   string      `json:"id,omitempty"`
}

// BackupRemoteFiles are the backups found in a storage.
type BackupRemoteFiles struct {
	Files []remote.File `json:"files"`
}

// BackupFetchResult is the downloaded file, ready for a restore.
type BackupFetchResult struct {
	Path string `json:"path"`
}

// BackupSignInFail tells the app why a sign-in did not finish.
type BackupSignInFail struct {
	Kind  remote.Kind `json:"kind"`
	Error string      `json:"error"`
}
