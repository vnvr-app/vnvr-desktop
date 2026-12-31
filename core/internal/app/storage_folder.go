package app

import (
	"context"
	"encoding/json"
	"errors"
	"strings"

	"github.com/vnvr-app/vnvr-desktop/core/internal/recorder"
	"github.com/vnvr-app/vnvr-desktop/core/internal/rpc"
	"github.com/vnvr-app/vnvr-desktop/core/internal/vault"
)

// PicturesLoginKey is where the login of the picture folder's network share is
// kept: a folderLogin.
const PicturesLoginKey = "pictures/share"

type folderLogin struct {
	Dir string `json:"dir"`
	recorder.Login
}

// PicturesLogin gives the login of a picture folder, if it has one.
func PicturesLogin(v vault.Vault) func(dir string) *recorder.Login {
	return func(dir string) *recorder.Login {
		b, err := v.Get(PicturesLoginKey)
		if err != nil {
			return nil
		}
		var l folderLogin
		if json.Unmarshal(b, &l) != nil || shareServer(l.Dir) == "" || shareServer(l.Dir) != shareServer(dir) {
			return nil
		}
		return &l.Login
	}
}

// shareServer is the server of \\server\share, in lower case.
func shareServer(dir string) string {
	rest, ok := strings.CutPrefix(dir, `\\`)
	if !ok {
		return ""
	}
	server, _, _ := strings.Cut(rest, `\`)
	return strings.ToLower(server)
}

func (a *App) storageFolder() rpc.StorageFolder {
	s := a.d.Pictures.Status()
	return rpc.StorageFolder{Dir: s.Dir, DefaultDir: s.Default, InUse: s.InUse, Offline: s.Offline, Network: s.Network, Free: s.Free, Total: s.Total, Away: s.Away}
}

func (a *App) storageFolderGet(context.Context, *rpc.Session, json.RawMessage) (any, error) {
	if a.d.Pictures == nil {
		return nil, errNoStorage
	}
	return a.storageFolder(), nil
}

// pictureLogin is the login to open dir with: the one given, or the one kept
// for the same server, also when that was given for the recordings.
func (a *App) pictureLogin(ctx context.Context, dir string, given *rpc.RecordingLogin) (*recorder.Login, error) {
	l, err := shareLogin(given)
	if l != nil || err != nil {
		return l, err
	}
	if l := PicturesLogin(a.d.Vault)(dir); l != nil {
		return l, nil
	}
	if server := shareServer(dir); server != "" && a.rec != nil {
		if c, err := a.rec.GetConfig(ctx); err == nil && shareServer(c.Dir) == server {
			return RecordingLogin(a.d.Vault)(), nil
		}
	}
	return nil, nil
}

func (a *App) storageFolderSet(ctx context.Context, _ *rpc.Session, raw json.RawMessage) (any, error) {
	if a.d.Pictures == nil {
		return nil, errNoStorage
	}
	var p rpc.StorageFolderSetParams
	if err := rpc.DecodeParams(raw, &p); err != nil {
		return nil, err
	}
	login, err := a.pictureLogin(ctx, p.Dir, p.Login)
	if err != nil {
		return nil, err
	}
	if err := a.d.Pictures.Set(ctx, p.Dir, login); err != nil {
		return nil, a.pictureFolderErr(err)
	}
	if login != nil {
		b, _ := json.Marshal(folderLogin{Dir: p.Dir, Login: *login})
		if err := a.d.Vault.Put(PicturesLoginKey, b); err != nil {
			return nil, err
		}
	}
	a.log.Info("picture folder changed", "default", p.Dir == "")
	if st := &a.storage; st.store != nil {
		st.mu.Lock()
		if st.measuring {
			st.again = true
		} else {
			a.measureStorageLocked()
		}
		st.mu.Unlock()
	}
	return a.storageFolder(), nil
}

func (a *App) storageFolderCheck(ctx context.Context, _ *rpc.Session, raw json.RawMessage) (any, error) {
	if a.d.Pictures == nil {
		return nil, errNoStorage
	}
	var p rpc.RecordingFolderCheckParams
	if err := rpc.DecodeParams(raw, &p); err != nil {
		return nil, err
	}
	login, err := a.pictureLogin(ctx, p.Dir, p.Login)
	if err != nil {
		return nil, err
	}
	c, err := recorder.TryFolder(p.Dir, login)
	if err != nil {
		return nil, a.pictureFolderErr(err)
	}
	return rpc.RecordingFolderCheck(c), nil
}

func (a *App) pictureFolderErr(err error) error {
	if errors.Is(err, recorder.ErrBadDir) {
		a.log.Info("picture folder refused", "err", rpc.Redact(err.Error()))
		return invalid("This folder cannot be used for pictures. Choose another folder.")
	}
	return a.folderErr(err)
}
