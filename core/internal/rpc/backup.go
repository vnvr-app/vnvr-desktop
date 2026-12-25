package rpc

import "github.com/vnvr-app/vnvr-desktop/core/internal/backup"

// Scheduled backups to a folder the user picks.
// Local only: a paired device never reaches these.
const (
	MethodBackupGet     = "backup.get"
	MethodBackupSet     = "backup.set"
	MethodBackupRun     = "backup.run"
	MethodBackupInspect = "backup.inspect"
	MethodBackupRestore = "backup.restore"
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
	Kind      string              `json:"kind"`
	Locations []backup.Location   `json:"locations"`
	Files     []backup.BackupFile `json:"files"`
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
