package installer

// Backup of the whole site store, the handover key included, as one age file
// under a password (scrypt): the phone's installer tools move to a new phone
// with it (docs/reference/handover.md).

import (
	"compress/gzip"
	"crypto/ed25519"
	"encoding/json"
	"errors"
	"io"
	"os"
	"slices"
	"strings"
	"unicode/utf8"

	"filippo.io/age"

	"github.com/vnvr-app/vnvr-desktop/core/internal/installer/handover"
)

const (
	backupType      = "vnvr-installer-backup"
	backupVersion   = 1
	minPassword     = 8
	maxBackupFile   = 64 << 20
	maxBackupPlain  = 128 << 20
	scryptLogN      = 16 // 64 MiB: what a phone can spare
	scryptMaxLogN   = 18
	restoreMerge    = "merge"
	restoreReplaces = "replace"
	keyPhone        = "phone"
	keyBackup       = "backup"
)

// Errors of backups; the messages are English keys the app translates.
var (
	ErrBackupPassword = errors.New("Wrong password for this backup")
	ErrNotBackup      = errors.New("This file is not a VNVR installer backup, or it is damaged")
	ErrBackupNewer    = errors.New("This backup is from a newer VNVR. Update the app.")
)

type backupDoc struct {
	Type  string `json:"type"`
	V     int    `json:"v"`
	At    int64  `json:"at"` // unix milliseconds
	State *state `json:"state"`
}

type backupParams struct {
	Path     string `json:"path"`
	Password string `json:"password"`
	Mode     string `json:"mode"`
	// Key says whose handover key stays after a restore: "phone" or "backup".
	// Empty is "phone" when adding and "backup" when replacing. A side that
	// has no key never wins over one that has.
	Key string `json:"key"`
}

type backupInfo struct {
	At        int64 `json:"at"`
	Customers int   `json:"customers"`
	Projects  int   `json:"projects"`
	Devices   int   `json:"devices"`
	// The handover codes of the backup's key and of this phone's, "" for none.
	Fingerprint        string `json:"fingerprint"`
	CurrentFingerprint string `json:"currentFingerprint"`
}

func keyCode(seed string) string {
	if seed == "" {
		return ""
	}
	k, err := handover.Key(seed)
	if err != nil {
		return ""
	}
	return handover.Fingerprint(k.Public().(ed25519.PublicKey))
}

func (d *backupDoc) info() backupInfo {
	n := 0
	for _, dev := range d.State.Devices {
		if dev.RemovedAt == 0 {
			n++
		}
	}
	return backupInfo{At: d.At, Customers: len(d.State.Customers), Projects: len(d.State.Projects), Devices: n}
}

func (s *Service) backup(p backupParams) (any, error) {
	if utf8.RuneCountInString(p.Password) < minPassword {
		return nil, invalid("Use a password of at least 8 characters")
	}
	if trivialPassword(p.Password) {
		return nil, invalid("Choose a password that is harder to guess")
	}
	if p.Path == "" {
		return nil, invalid("parameters")
	}
	rcp, err := age.NewScryptRecipient(p.Password)
	if err != nil {
		return nil, ErrSave
	}
	rcp.SetWorkFactor(scryptLogN)
	doc := backupDoc{Type: backupType, V: backupVersion, At: s.now().UnixMilli(), State: s.state}
	f, err := os.OpenFile(p.Path, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o600)
	if err != nil {
		return nil, ErrSave
	}
	ok := false
	defer func() {
		f.Close()
		if !ok {
			os.Remove(p.Path)
		}
	}()
	enc, err := age.Encrypt(f, rcp)
	if err != nil {
		return nil, ErrSave
	}
	gz := gzip.NewWriter(enc)
	if err := json.NewEncoder(gz).Encode(doc); err != nil {
		return nil, ErrSave
	}
	if gz.Close() != nil || enc.Close() != nil || f.Sync() != nil {
		return nil, ErrSave
	}
	ok = true
	return doc.info(), nil
}

// Words the most used passwords are made of, once trailing digits are cut.
var commonWords = []string{"password", "passw0rd", "qwerty", "qwertyui", "qwertyuiop", "iloveyou", "admin", "welcome", "matkhau", "abc", "asdfghjk", "asdfghjkl", "1q2w3e4r", "1qaz2wsx"}

// trivialPassword catches what is tried first: one character or a short group
// repeated, a straight run (12345678, abcdefgh, 87654321) and a common word
// with digits after it. The backup holds every camera login, offline.
func trivialPassword(p string) bool {
	r := []rune(strings.ToLower(strings.TrimSpace(p)))
	if len(r) < minPassword {
		return true
	}
	for n := 1; n <= 4; n++ {
		repeats := true
		for i := n; i < len(r) && repeats; i++ {
			repeats = r[i] == r[i-n]
		}
		if repeats {
			return true
		}
	}
	for _, step := range []rune{1, -1} {
		run := true
		for i := 1; i < len(r) && run; i++ {
			d := r[i] - r[i-1]
			// Digits wrap: 1234567890.
			run = d == step || (step == 1 && r[i-1] == '9' && r[i] == '0') || (step == -1 && r[i-1] == '0' && r[i] == '9')
		}
		if run {
			return true
		}
	}
	s := string(r)
	return slices.Contains(commonWords, s) || slices.Contains(commonWords, strings.TrimRight(s, "0123456789!@#"))
}

func readBackup(p backupParams) (*backupDoc, error) {
	f, err := os.Open(p.Path)
	if err != nil {
		return nil, ErrNotBackup
	}
	defer f.Close()
	if st, err := f.Stat(); err != nil || st.Size() > maxBackupFile {
		return nil, ErrNotBackup
	}
	id, err := age.NewScryptIdentity(p.Password)
	if err != nil {
		return nil, ErrBackupPassword
	}
	id.SetMaxWorkFactor(scryptMaxLogN)
	dec, err := age.Decrypt(f, id)
	if err != nil {
		var no *age.NoIdentityMatchError
		if errors.As(err, &no) {
			return nil, ErrBackupPassword
		}
		return nil, ErrNotBackup
	}
	gz, err := gzip.NewReader(dec)
	if err != nil {
		return nil, ErrNotBackup
	}
	plain, err := io.ReadAll(io.LimitReader(gz, maxBackupPlain+1))
	if err != nil || len(plain) > maxBackupPlain {
		return nil, ErrNotBackup
	}
	var d backupDoc
	if err := json.Unmarshal(plain, &d); err != nil || d.Type != backupType || d.State == nil {
		return nil, ErrNotBackup
	}
	if d.V > backupVersion || d.State.V > stateVersion {
		return nil, ErrBackupNewer
	}
	if d.State.V != stateVersion {
		return nil, ErrNotBackup
	}
	return &d, nil
}

func (s *Service) inspectBackup(p backupParams) (any, error) {
	d, err := readBackup(p)
	if err != nil {
		return nil, err
	}
	in := d.info()
	in.Fingerprint = keyCode(d.State.Key)
	// No store is needed to look into a backup.
	if s.state != nil {
		in.CurrentFingerprint = keyCode(s.state.Key)
	}
	return in, nil
}

// restoreBackup puts a backup into the open store. "replace" takes the backup
// as it is; "merge" adds what the store does not have and changes nothing it
// has. Either way a package may have been built since the backup was made, so
// revision numbers it may have used are skipped.
func (s *Service) restoreBackup(p backupParams) (any, error) {
	if (p.Mode != restoreMerge && p.Mode != restoreReplaces) || (p.Key != "" && p.Key != keyPhone && p.Key != keyBackup) {
		return nil, invalid("parameters")
	}
	d, err := readBackup(p)
	if err != nil {
		return nil, err
	}
	in := d.State
	for i := range in.Projects {
		if in.Projects[i].Revision > 0 {
			in.Projects[i].Revision++
		}
	}
	for _, r := range in.Records {
		if r != nil {
			r.BuiltHash = ""
		}
	}
	choice := p.Key
	if choice == "" {
		choice = keyPhone
		if p.Mode == restoreReplaces {
			choice = keyBackup
		}
	}
	err = s.update(func(st *state) error {
		key := st.Key
		if key == "" || (choice == keyBackup && in.Key != "") {
			key = in.Key
		}
		if p.Mode == restoreReplaces {
			*st = *in
		} else {
			merge(st, in)
		}
		st.Key = key
		return nil
	})
	if err != nil {
		return nil, err
	}
	return d.info(), nil
}

func merge(st, in *state) {
	for _, c := range in.Customers {
		if !slices.ContainsFunc(st.Customers, func(x Customer) bool { return x.ID == c.ID }) {
			st.Customers = append(st.Customers, c)
		}
	}
	for _, p := range in.Projects {
		if st.project(p.ID) != nil {
			continue
		}
		st.Projects = append(st.Projects, p)
		if r := in.Records[p.ID]; r != nil {
			if st.Records == nil {
				st.Records = map[string]*record{}
			}
			st.Records[p.ID] = r
		}
		for _, h := range in.Handovers {
			if h.ProjectID == p.ID {
				st.Handovers = append(st.Handovers, h)
			}
		}
	}
	for _, dev := range in.Devices {
		if st.device(dev.ID) == nil {
			st.Devices = append(st.Devices, dev)
		}
	}
	for _, pr := range in.Prices {
		if !slices.ContainsFunc(st.Prices, func(x Price) bool { return x.ID == pr.ID }) {
			st.Prices = append(st.Prices, pr)
		}
	}
	for _, m := range in.Models {
		if !slices.ContainsFunc(st.Models, func(x Model) bool { return x.ID == m.ID }) {
			st.Models = append(st.Models, m)
		}
	}
	for _, c := range in.Checklists {
		if !slices.ContainsFunc(st.Checklists, func(x Checklist) bool { return x.ID == c.ID }) {
			st.Checklists = append(st.Checklists, c)
		}
	}
	for _, doc := range in.Documents {
		if st.project(doc.ProjectID) != nil && !slices.ContainsFunc(st.Documents, func(x Document) bool { return x.ID == doc.ID }) {
			st.Documents = append(st.Documents, doc)
		}
	}
	for _, mark := range in.Legacy {
		if !slices.Contains(st.Legacy, mark) {
			st.Legacy = append(st.Legacy, mark)
		}
	}
}
