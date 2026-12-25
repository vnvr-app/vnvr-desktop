package installer

import (
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"sync"
	"time"

	"github.com/vnvr-app/vnvr-desktop/core/internal/hub/proto"
)

// Errors. The messages are English keys the app translates.
var (
	// ErrInvalid prefixes every check message.
	ErrInvalid  = errors.New("Invalid")
	ErrNotOpen  = errors.New("The installer data is not open")
	ErrNotFound = errors.New("Not found in the installer data")
	ErrSave     = errors.New("Could not save the installer data. Nothing was changed.")
)

func invalid(msg string) error { return fmt.Errorf("%w: %s", ErrInvalid, msg) }

// Methods of Call.
const (
	MethodOpen          = "store.open"
	MethodRestore       = "store.restorePrevious"
	MethodSetAside      = "store.setAside"
	MethodSnapshot      = "store.snapshot"
	MethodImportLegacy  = "store.importLegacy"
	MethodCustomerSave  = "customer.save"
	MethodCustomerDel   = "customer.delete"
	MethodProjectSave   = "project.save"
	MethodProjectDel    = "project.delete"
	MethodProjectActive = "project.setActive"
	MethodDeviceSave    = "device.save"
	MethodDeviceDel     = "device.delete"
	MethodDeviceAssign  = "device.assign"
	MethodReceiveCode   = "handover.receiveCode"
	MethodReadCode      = "handover.readCode"
	MethodBuild         = "handover.build"
	MethodDelivered     = "handover.delivered"
	MethodHandoverOpen  = "handover.open"
	MethodBackup        = "store.backup"
	MethodInspectBackup = "store.inspectBackup"
	MethodRestoreBackup = "store.restore"
)

// Service runs the methods; safe for concurrent use. The zero value is ready.
type Service struct {
	// Now is the clock; nil means time.Now.
	Now func() time.Time

	mu    sync.Mutex
	dir   string
	key   []byte
	state *state // nil until store.open succeeds
}

func (s *Service) now() time.Time {
	if s.Now != nil {
		return s.Now()
	}
	return time.Now()
}

// Call runs one method with JSON parameters and returns a JSON result. Errors
// never carry a parameter value.
func (s *Service) Call(method, paramsJSON string) (string, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	res, err := s.call(method, []byte(paramsJSON))
	if err != nil {
		return "", err
	}
	if res == nil {
		return "{}", nil
	}
	b, err := json.Marshal(res)
	return string(b), err
}

func params[T any](raw []byte) (T, error) {
	var p T
	if len(raw) == 0 {
		return p, nil
	}
	if err := json.Unmarshal(raw, &p); err != nil {
		return p, invalid("parameters")
	}
	return p, nil
}

func run[T any](raw []byte, f func(T) (any, error)) (any, error) {
	p, err := params[T](raw)
	if err != nil {
		return nil, err
	}
	return f(p)
}

type idParams struct {
	ID string `json:"id"`
}

func (s *Service) call(method string, raw []byte) (any, error) {
	// The receiving side needs no store.
	switch method {
	case MethodOpen:
		return run(raw, s.open)
	case MethodRestore:
		return run(raw, s.restore)
	case MethodSetAside:
		return run(raw, s.setAside)
	case MethodReadCode:
		return run(raw, s.readCode)
	case MethodReceiveCode:
		return run(raw, s.receiveCode)
	case MethodHandoverOpen:
		return run(raw, s.handoverOpen)
	case MethodInspectBackup:
		return run(raw, s.inspectBackup)
	}
	var f func() (any, error)
	switch method {
	case MethodSnapshot:
		f = func() (any, error) { return s.snapshot(), nil }
	case MethodImportLegacy:
		f = func() (any, error) { return run(raw, s.importLegacy) }
	case MethodCustomerSave:
		f = func() (any, error) { return run(raw, s.saveCustomer) }
	case MethodCustomerDel:
		f = func() (any, error) { return run(raw, s.deleteCustomer) }
	case MethodProjectSave:
		f = func() (any, error) { return run(raw, s.saveProject) }
	case MethodProjectDel:
		f = func() (any, error) { return run(raw, s.deleteProject) }
	case MethodProjectActive:
		f = func() (any, error) { return run(raw, s.setActive) }
	case MethodDeviceSave:
		f = func() (any, error) { return run(raw, s.saveDevice) }
	case MethodDeviceDel:
		f = func() (any, error) { return run(raw, s.deleteDevice) }
	case MethodDeviceAssign:
		f = func() (any, error) { return run(raw, s.assign) }
	case MethodPriceSave:
		f = func() (any, error) { return run(raw, s.savePrice) }
	case MethodPriceDel:
		f = func() (any, error) { return run(raw, s.deletePrice) }
	case MethodListSave:
		f = func() (any, error) { return run(raw, s.saveChecklist) }
	case MethodListDel:
		f = func() (any, error) { return run(raw, s.deleteChecklist) }
	case MethodModelSave:
		f = func() (any, error) { return run(raw, s.saveModel) }
	case MethodModelDel:
		f = func() (any, error) { return run(raw, s.deleteModel) }
	case MethodDocSave:
		f = func() (any, error) { return run(raw, s.saveDocument) }
	case MethodDocList:
		f = func() (any, error) { return run(raw, s.listDocuments) }
	case MethodDocDel:
		f = func() (any, error) { return run(raw, s.deleteDocument) }
	case MethodBuild:
		f = func() (any, error) { return run(raw, s.build) }
	case MethodDelivered:
		f = func() (any, error) { return run(raw, s.delivered) }
	case MethodBackup:
		f = func() (any, error) { return run(raw, s.backup) }
	case MethodRestoreBackup:
		f = func() (any, error) { return run(raw, s.restoreBackup) }
	default:
		return nil, invalid("method")
	}
	if s.state == nil {
		return nil, ErrNotOpen
	}
	return f()
}

type openParams struct {
	Dir string `json:"dir"`
	Key string `json:"key"`
}

func (s *Service) open(p openParams) (any, error) {
	// A failed open leaves nothing open: no later call can write.
	s.state, s.key, s.dir = nil, nil, ""
	key, err := p.key()
	if err != nil {
		return nil, err
	}
	if err := os.MkdirAll(p.Dir, 0o700); err != nil {
		return nil, ErrRead
	}
	st, err := readFile(p.Dir, key)
	if err != nil {
		return nil, err
	}
	s.state, s.key, s.dir = st, key, p.Dir
	return nil, nil
}

func (p openParams) key() ([]byte, error) {
	key, err := proto.UnB64(p.Key, 32)
	if err != nil || p.Dir == "" {
		return nil, invalid("parameters")
	}
	return key, nil
}

// restore puts the previous copy in place of a store that cannot be read and
// opens it. The unreadable file is kept aside. A readable store, one from a
// newer version, or a copy this key cannot read changes nothing.
func (s *Service) restore(p openParams) (any, error) {
	key, err := p.key()
	if err != nil {
		return nil, err
	}
	st, err := restoreFile(p.Dir, key, s.now())
	if err != nil {
		return nil, err
	}
	s.state, s.key, s.dir = st, key, p.Dir
	return nil, nil
}

// setAside moves a store that cannot be read out of the way, with its previous
// copy, and opens an empty one. A phone set up from another phone's system
// backup has the file but not its key; this is how a .vnvrbak gets in.
func (s *Service) setAside(p openParams) (any, error) {
	key, err := p.key()
	if err != nil {
		return nil, err
	}
	if err := setAsideFiles(p.Dir, key, s.now()); err != nil {
		return nil, err
	}
	return s.open(p)
}

// update applies f to a copy of the state and keeps the copy only if it was
// written, so memory and file never differ.
func (s *Service) update(f func(*state) error) error {
	b, err := json.Marshal(s.state)
	if err != nil {
		return ErrSave
	}
	var next state
	if err := json.Unmarshal(b, &next); err != nil {
		return ErrSave
	}
	if err := f(&next); err != nil {
		return err
	}
	if err := writeFile(s.dir, s.key, &next); err != nil {
		return ErrSave
	}
	s.state = &next
	return nil
}

// newID is 16 random bytes, base64url.
func newID() string {
	b := make([]byte, 16)
	_, _ = rand.Read(b) // never fails (crypto/rand)
	return proto.B64(b)
}
