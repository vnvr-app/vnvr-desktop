package ai

import (
	"context"
	"slices"
	"strings"

	"github.com/vnvr-app/vnvr-desktop/core/internal/ai/zone"
	"github.com/vnvr-app/vnvr-desktop/core/internal/model"
	"github.com/vnvr-app/vnvr-desktop/core/internal/store"
)

// The kinds of monitoring the user switches on and off for the whole
// computer, on top of each camera's settings. A kind that is off records
// nothing; the cameras keep their settings.
const (
	ModuleVisits  = "visits"  // vehicles in and out of gates
	ModuleCount   = "count"   // vehicle counting
	ModuleRules   = "rules"   // violations
	ModuleVehicle = "vehicle" // vehicle detection events
	ModulePerson  = "person"  // person detection events
	ModulePeople  = "people"  // known people
)

// Modules lists every switch.
var Modules = []string{ModuleVisits, ModuleCount, ModuleRules, ModuleVehicle, ModulePerson, ModulePeople}

// ModulesOffKey is the setting holding the kinds that are off, comma
// separated; written only by ai.modules.set, which is audited.
const ModulesOffKey = "ai.off"

// Off lists the kinds that are switched off.
func Off(ctx context.Context, st store.Store) []string {
	v, err := st.GetSetting(ctx, ModulesOffKey)
	if err != nil {
		return nil
	}
	saved := strings.Split(v, ",")
	var out []string
	for _, m := range Modules {
		if slices.Contains(saved, m) {
			out = append(out, m)
		}
	}
	return out
}

// IsOff reports whether one kind is switched off.
func IsOff(ctx context.Context, st store.Store, module string) bool {
	return slices.Contains(Off(ctx, st), module)
}

// SetModule switches one kind on or off.
func SetModule(ctx context.Context, st store.Store, module string, on bool) error {
	off := slices.DeleteFunc(Off(ctx, st), func(m string) bool { return m == module })
	if !on {
		off = append(off, module)
	}
	return st.SetSetting(ctx, ModulesOffKey, strings.Join(off, ","))
}

// withModules takes what is switched off out of a channel's session, so the
// sidecar does not work on it either.
func (cs ChannelSettings) withModules(off []string) ChannelSettings {
	if slices.Contains(off, ModulePeople) {
		cs.People = false
	}
	if slices.Contains(off, ModuleRules) {
		cs.Rules = nil
	}
	return cs
}

// vehicleClasses are the built-in classes recorded as vehicles.
var vehicleClasses = []string{"bicycle", "car", "motorbike", "bus", "truck"}

// needed gives the session a channel should have with these kinds off, and
// false when nothing needs it: then it is not analysed at all. Plates are read
// only for the vehicle log or vehicle events.
func (cs ChannelSettings) needed(off []string) (ChannelSettings, bool) {
	cs = cs.withModules(off)
	on := func(m string) bool { return !slices.Contains(off, m) }
	if !on(ModuleVisits) && !on(ModuleVehicle) {
		cs.Plates = false
	}
	// No kinds chosen means every class; a class chosen by name that is
	// neither a person nor a vehicle has no switch and keeps the channel.
	wants := func(match func(string) bool) bool { return len(cs.Kinds) == 0 || slices.ContainsFunc(cs.Kinds, match) }
	person := func(c string) bool { return c == "person" }
	vehicle := func(c string) bool { return slices.Contains(vehicleClasses, c) }
	other := slices.ContainsFunc(cs.Kinds, func(c string) bool { return !person(c) && !vehicle(c) })
	return cs, cs.Plates || cs.People || len(cs.Rules) > 0 || other ||
		on(ModuleCount) && len(zone.Lines(cs.Zones)) > 0 ||
		on(ModulePerson) && wants(person) ||
		on(ModuleVehicle) && wants(vehicle)
}

// eventOff reports whether a detection event of this kind is not recorded.
func eventOff(off []string, kind model.EventKind) bool {
	return kind == model.EventPerson && slices.Contains(off, ModulePerson) ||
		kind == model.EventVehicle && slices.Contains(off, ModuleVehicle)
}
