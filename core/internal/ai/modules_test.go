package ai

import (
	"testing"

	"github.com/vnvr-app/vnvr-desktop/core/internal/ai/rules"
	"github.com/vnvr-app/vnvr-desktop/core/internal/model"
)

func TestModulesOff(t *testing.T) {
	cs := ChannelSettings{Enabled: true, People: true, Rules: []rules.Spec{{Enabled: true}}}
	got := cs.withModules([]string{ModulePeople, ModuleRules})
	if got.People || got.Rules != nil || !got.Enabled {
		t.Fatalf("got %+v", got)
	}
	if kept := cs.withModules([]string{ModuleVisits}); !kept.People || len(kept.Rules) != 1 {
		t.Fatalf("got %+v", kept)
	}
	off := []string{ModuleVehicle}
	if !eventOff(off, model.EventVehicle) || eventOff(off, model.EventPerson) || eventOff(off, model.EventOther) {
		t.Fatal("wrong events switched off")
	}
}

func TestNeeded(t *testing.T) {
	all := Modules
	cs := ChannelSettings{Enabled: true, Plates: true, People: true}
	if _, ok := cs.needed(all); ok {
		t.Fatal("everything off still analyses")
	}
	s, ok := cs.needed([]string{ModuleVisits, ModuleVehicle, ModulePeople})
	if !ok || s.Plates {
		t.Fatalf("plates still read without a vehicle log: %v %v", s.Plates, ok)
	}
	if _, ok := (ChannelSettings{Enabled: true, Kinds: []string{"car"}}).needed([]string{ModuleVehicle, ModuleCount, ModuleVisits}); ok {
		t.Fatal("a car camera is needed for people")
	}
	if _, ok := (ChannelSettings{Enabled: true, Kinds: []string{"dog"}}).needed(all); !ok {
		t.Fatal("a class without a switch is dropped")
	}
}
