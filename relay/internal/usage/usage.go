// Package usage keeps TURN bytes per Hub per calendar month (UTC) in one
// JSON file (docs/reference/relay-licence.md). The relay is otherwise
// stateless; this file is the only thing worth a volume, and losing it only
// forgives a month of usage.
package usage

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"sync"
	"time"
)

// Month is "2006-01" in UTC.
func Month(t time.Time) string { return t.UTC().Format("2006-01") }

// MonthStart and NextMonth bound the month t is in (UTC).
func MonthStart(t time.Time) time.Time {
	t = t.UTC()
	return time.Date(t.Year(), t.Month(), 1, 0, 0, 0, 0, time.UTC)
}

// NextMonth is when the month of t resets.
func NextMonth(t time.Time) time.Time { return MonthStart(t).AddDate(0, 1, 0) }

// Store counts bytes in memory and saves them to Path (if set).
type Store struct {
	Path string
	Now  func() time.Time

	mu    sync.Mutex
	data  file
	dirty bool
}

type file struct {
	V      int                         `json:"v"`
	Months map[string]map[string]int64 `json:"months"` // month -> hub id -> bytes
	// Cloudflare reports a running total per day, not deltas: Days is what
	// has been counted of it (day -> hub id -> bytes; "" = no Hub), and
	// Cloudflare the bytes per month, all Hubs, that it bills.
	Days       map[string]map[string]int64 `json:"cfDays,omitempty"`
	Cloudflare map[string]int64            `json:"cfMonths,omitempty"`
	// Accounts is whose each Hub is (hub id -> account), as its licence said:
	// the Hubs of one account share its allowance.
	Accounts map[string]string `json:"accounts,omitempty"`
}

// Open loads path ("" keeps usage in memory only).
func Open(path string, now func() time.Time) (*Store, error) {
	if now == nil {
		now = time.Now
	}
	s := &Store{Path: path, Now: now, data: file{V: 1, Months: map[string]map[string]int64{}}}
	if path == "" {
		return s, nil
	}
	b, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return s, nil
	}
	if err != nil {
		return nil, err
	}
	var f file
	if err := json.Unmarshal(b, &f); err != nil {
		return nil, errors.New("usage: " + path + " is not a usage file")
	}
	if f.Months == nil {
		f.Months = map[string]map[string]int64{}
	}
	s.data = f
	return s, nil
}

// Add counts n bytes for hub in the current month.
func (s *Store) Add(hub string, n int64) {
	if n <= 0 || hub == "" {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.addLocked(Month(s.Now()), hub, n)
}

// SetCloudflareDay takes the totals of one day (UTC) so far and counts what
// is new since the last call, also across restarts. Totals that go down
// (Cloudflare estimates from samples) are not taken back.
func (s *Store) SetCloudflareDay(day time.Time, totals map[string]int64) {
	d, m := day.UTC().Format(time.DateOnly), Month(day)
	s.mu.Lock()
	defer s.mu.Unlock()
	seen := s.data.Days[d]
	for hub, total := range totals {
		n := total - seen[hub]
		if n <= 0 {
			continue
		}
		if seen == nil {
			if s.data.Days == nil {
				s.data.Days = map[string]map[string]int64{}
			}
			seen = map[string]int64{}
			s.data.Days[d] = seen
		}
		if s.data.Cloudflare == nil {
			s.data.Cloudflare = map[string]int64{}
		}
		seen[hub] = total
		s.data.Cloudflare[m] += n
		if hub != "" {
			s.addLocked(m, hub, n)
		}
		s.dirty = true
	}
	oldest := s.Now().UTC().AddDate(0, 0, -3).Format(time.DateOnly)
	for k := range s.data.Days {
		if k < oldest {
			delete(s.data.Days, k)
		}
	}
	prev := Month(MonthStart(s.Now()).AddDate(0, -1, 0))
	for k := range s.data.Cloudflare {
		if k < prev {
			delete(s.data.Cloudflare, k)
		}
	}
}

// CloudflareUsed is this month's Cloudflare TURN bytes of all Hubs.
func (s *Store) CloudflareUsed() int64 {
	m := Month(s.Now())
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.data.Cloudflare[m]
}

func (s *Store) addLocked(m, hub string, n int64) {
	hm := s.data.Months[m]
	if hm == nil {
		hm = map[string]int64{}
		s.data.Months[m] = hm
		// Keep this month and the one before (for support questions).
		now := s.Now()
		prev := Month(MonthStart(now).AddDate(0, -1, 0))
		for k := range s.data.Months {
			if k != Month(now) && k != prev {
				delete(s.data.Months, k)
			}
		}
	}
	hm[hub] += n
	s.dirty = true
}

// SetAccount records that hub belongs to account.
func (s *Store) SetAccount(hub, account string) {
	if hub == "" || account == "" {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.data.Accounts[hub] == account {
		return
	}
	if s.data.Accounts == nil {
		s.data.Accounts = map[string]string{}
	}
	s.data.Accounts[hub] = account
	s.dirty = true
}

// Used is what counts against hub's allowance this month: its own bytes, and
// those of every other Hub of its account, so that reinstalling does not
// start a new month.
func (s *Store) Used(hub string) int64 {
	m := Month(s.Now())
	s.mu.Lock()
	defer s.mu.Unlock()
	account := s.data.Accounts[hub]
	if account == "" {
		return s.data.Months[m][hub]
	}
	return s.accountLocked(m, account)
}

// UsedByAccount is this month's bytes of every Hub of account.
func (s *Store) UsedByAccount(account string) int64 {
	m := Month(s.Now())
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.accountLocked(m, account)
}

func (s *Store) accountLocked(m, account string) int64 {
	if account == "" {
		return 0
	}
	var n int64
	for h, b := range s.data.Months[m] {
		if s.data.Accounts[h] == account {
			n += b
		}
	}
	return n
}

// Hubs is the number of hubs with usage this month.
func (s *Store) Hubs() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return len(s.data.Months[Month(s.Now())])
}

// Save writes the file atomically if anything changed.
func (s *Store) Save() error {
	s.mu.Lock()
	if s.Path == "" || !s.dirty {
		s.mu.Unlock()
		return nil
	}
	b, err := json.Marshal(s.data)
	s.dirty = false
	s.mu.Unlock()
	if err != nil {
		return err
	}
	if err := writeAtomic(s.Path, b); err != nil {
		s.mu.Lock()
		s.dirty = true
		s.mu.Unlock()
		return err
	}
	return nil
}

func writeAtomic(path string, b []byte) error {
	dir := filepath.Dir(path)
	f, err := os.CreateTemp(dir, ".usage-*")
	if err != nil {
		return err
	}
	tmp := f.Name()
	_, err = f.Write(b)
	if err == nil {
		err = f.Sync()
	}
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	if err == nil {
		err = os.Rename(tmp, path)
	}
	if err != nil {
		os.Remove(tmp)
	}
	return err
}
