package rpc

import (
	"time"

	"github.com/vnvr-app/vnvr-desktop/core/internal/offsite"
)

// Clips and recordings sent to the user's own storage. Connections are made
// with backup.connect. Local only: a paired device never reaches these.
const (
	MethodOffsiteGet      = "offsite.get"
	MethodOffsiteSet      = "offsite.set"
	MethodOffsiteEstimate = "offsite.estimate"
	MethodOffsiteRetry    = "offsite.retry"
	MethodOffsiteFiles    = "offsite.files"
	MethodOffsiteScan     = "offsite.scan"
	MethodOffsiteUnlock   = "offsite.unlock"
	MethodOffsiteOpen     = "offsite.open"
	MethodOffsiteSave     = "offsite.save"
	MethodOffsiteDelete   = "offsite.delete"
	// NotifyOffsite carries an offsite.Status.
	NotifyOffsite = "offsite.status"
)

// OffsiteCamera is a channel and whether this computer records it: clips are
// cut from these recordings.
type OffsiteCamera struct {
	DeviceID string `json:"deviceId"`
	Channel  int    `json:"channel"`
	Name     string `json:"name"`
	Recorded bool   `json:"recorded"`
}

// OffsiteInfo is the setup and its state.
type OffsiteInfo struct {
	Config      offsite.Config  `json:"config"`
	HasPassword bool            `json:"hasPassword"`
	Status      offsite.Status  `json:"status"`
	Cameras     []OffsiteCamera `json:"cameras"`
}

// OffsiteSetParams saves the setup; Password nil keeps the saved one.
type OffsiteSetParams struct {
	Config   offsite.Config `json:"config"`
	Password *string        `json:"password,omitempty"`
}

// OffsiteEstimateParams is the setup to work out.
type OffsiteEstimateParams struct {
	Config offsite.Config `json:"config"`
}

// OffsiteFilesParams selects files on the storage, newest first.
type OffsiteFilesParams struct {
	From     time.Time `json:"from,omitzero"`
	To       time.Time `json:"to,omitzero"`
	DeviceID string    `json:"deviceId,omitempty"`
	Channel  int       `json:"channel,omitempty"`
	Kind     string    `json:"kind,omitempty"`
	Limit    int       `json:"limit,omitempty"`
}

// OffsiteFilesResult are the files found.
type OffsiteFilesResult struct {
	Files []offsite.File `json:"files"`
}

// OffsiteScanResult counts the files that were not known here.
type OffsiteScanResult struct {
	Added int `json:"added"`
}

// OffsiteUnlockParams has the password another computer encrypted with.
type OffsiteUnlockParams struct {
	Password string `json:"password"`
}

// OffsiteUnlockResult counts the computers whose files opened.
type OffsiteUnlockResult struct {
	Opened int `json:"opened"`
}

// OffsiteIDParams names a file.
type OffsiteIDParams struct {
	ID int64 `json:"id"`
}

// OffsiteOpenResult plays a file.
type OffsiteOpenResult struct {
	URL  string `json:"url"`
	Mime string `json:"mime"`
}

// OffsiteSaveResult is where the file was saved on this computer.
type OffsiteSaveResult struct {
	Path string `json:"path"`
}

// OffsiteDeleteParams names the files to delete from the storage.
type OffsiteDeleteParams struct {
	IDs []int64 `json:"ids"`
}

// OffsiteDeleteResult counts the files deleted.
type OffsiteDeleteResult struct {
	Deleted int `json:"deleted"`
}
