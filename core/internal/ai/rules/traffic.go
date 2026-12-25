package rules

// Traffic types are announced but not
// built: ai.rules.types lists them with ready: false so the UI can show what
// is coming, and Normalize refuses them. Each later becomes a module like
// parked.go and passes its Factory here instead of nil. Nothing else
// changes: Spec.Params, Violation.Detail and the ai_violations row already
// carry whatever a type measures.
//
// Notes for whoever builds them:
//   - no_stopping / no_parking: the parked measure (Object.StillSince, In)
//     plus a jam guard: skip when most vehicles in the area stand still.
//   - wrong_way / solid_line: Frame.Crossings, like line_cross.
//   - red_light: a "signal" zone type and a light state in Frame.
//   - no_helmet: a detector class "no_helmet" on >= 3 frames of a rider.
//   - speeding: two lines and a real distance; time between the crossings.

func init() {
	vehicles := []string{"car", "truck", "bus", "motorbike"}
	Register(Type{Type: "no_stopping", Group: GroupTraffic, Zone: NeedArea, Classes: vehicles,
		Params: []Param{{Name: "seconds", Kind: ParamNumber, Unit: "s", Min: 5, Max: 3600, Step: 1, Default: 30}}}, nil)
	Register(Type{Type: "no_parking", Group: GroupTraffic, Zone: NeedArea, Classes: vehicles,
		Params: []Param{{Name: "minutes", Kind: ParamNumber, Unit: "min", Min: 1, Max: 1440, Default: 5}}}, nil)
	Register(Type{Type: "wrong_way", Group: GroupTraffic, Zone: NeedLine, Classes: vehicles,
		Params: []Param{{Name: "dir", Kind: ParamEnum, Options: []string{DirIn, DirOut}, DefaultStr: DirIn}}}, nil)
	Register(Type{Type: "solid_line", Group: GroupTraffic, Zone: NeedLine, Classes: vehicles}, nil)
	Register(Type{Type: "red_light", Group: GroupTraffic, Zone: NeedLine, Classes: vehicles,
		Params: []Param{{Name: "dir", Kind: ParamEnum, Options: []string{DirIn, DirOut}, DefaultStr: DirIn},
			{Name: "graceMs", Kind: ParamNumber, Unit: "ms", Min: 0, Max: 5000, Step: 1, Default: 500}}}, nil)
	Register(Type{Type: "no_helmet", Group: GroupTraffic, Zone: NeedArea, Classes: []string{"motorbike"}}, nil)
	Register(Type{Type: "speeding", Group: GroupTraffic, Zone: NeedLine, Classes: vehicles,
		Params: []Param{{Name: "meters", Kind: ParamNumber, Unit: "m", Min: 5, Max: 500, Default: 20},
			{Name: "kmh", Kind: ParamNumber, Unit: "km/h", Min: 5, Max: 200, Step: 1, Default: 50}}}, nil)
}
