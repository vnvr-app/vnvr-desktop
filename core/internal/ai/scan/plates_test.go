package scan

import (
	"context"
	"testing"
	"time"
)

// A plate scan has its own coverage: what was read for people and vehicles
// is read again for plates, once, with the plate models.
func TestPlateScan(t *testing.T) {
	e := newEnv(t, false)
	ctx := context.Background()
	q := Query{Channels: []Channel{{DeviceID: "dev1", Channel: 1}}, From: t0, To: t0.Add(time.Hour)}
	wait := func(id string) {
		t.Helper()
		for range 500 {
			p, err := e.m.Status(id)
			if err != nil {
				t.Fatal(err)
			}
			if p.State == StateDone {
				return
			}
			time.Sleep(10 * time.Millisecond)
		}
		t.Fatal("scan did not end")
	}
	res, err := e.m.Search(ctx, q)
	if err != nil {
		t.Fatal(err)
	}
	wait(res.JobID)
	q.Plates = true
	res, err = e.m.Search(ctx, q)
	if err != nil || res.JobID == "" || len(res.Results) != 0 {
		t.Fatalf("plates after an object scan: %+v %v", res, err)
	}
	wait(res.JobID)
	e.ana.mu.Lock()
	last := e.ana.specs[len(e.ana.specs)-1]
	e.ana.mu.Unlock()
	if !last.Plates || last.FPS != plateFPS {
		t.Fatalf("spec %+v", last)
	}
	if res, err = e.m.Search(ctx, q); err != nil || res.JobID != "" {
		t.Fatalf("read twice: %+v %v", res, err)
	}
}
