package audit

import (
	"context"
	"encoding/csv"
	"io"
	"strconv"
	"strings"
	"time"

	"github.com/vnvr-app/vnvr-desktop/core/internal/store"
)

// CSVHeader is the first row of an export.
var CSVHeader = []string{"id", "time", "kind", "actor_kind", "actor_id", "actor_name", "target", "detail", "prev_hash", "hash"}

// cell neutralises spreadsheet formulas (a cell starting with = + - @ is
// run by spreadsheet apps) by prefixing a quote.
func cell(s string) string {
	if s != "" && strings.ContainsRune("=+-@\t\r", rune(s[0])) {
		return "'" + s
	}
	return s
}

// WriteCSV writes the entries matching q, oldest first, with every field
// needed to check the chain again (prev_hash, hash, raw detail).
func (l *Log) WriteCSV(ctx context.Context, w io.Writer, q Query) (int, error) {
	cw := csv.NewWriter(w)
	if err := cw.Write(CSVHeader); err != nil {
		return 0, err
	}
	n := 0
	var after int64
	for {
		page, err := l.o.Store.ListAudit(ctx, store.AuditQuery{Asc: true, AfterID: after, From: q.From, To: q.To,
			Kinds: q.Kinds, Actor: q.Actor, Limit: 1000})
		if err != nil {
			return n, err
		}
		for _, e := range page {
			rec := []string{strconv.FormatInt(e.ID, 10), e.Time.UTC().Format(time.RFC3339Nano), e.Kind, e.ActorKind,
				cell(e.ActorID), cell(e.ActorName), cell(e.Target), cell(e.Detail), e.PrevHash, e.Hash}
			if err := cw.Write(rec); err != nil {
				return n, err
			}
			n++
		}
		if len(page) < 1000 {
			break
		}
		after = page[len(page)-1].ID
	}
	cw.Flush()
	return n, cw.Error()
}
