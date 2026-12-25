package gate

// Keeping what a newer VNVR saved. A newer VNVR may add fields to a gate's lanes or webhook, or a
// new kind. When this build saves the gate again, for instance after the user
// went back to an older version, it must not drop what it does not know.

import (
	"encoding/json"
	"reflect"
	"strings"
)

// knownKeys lists the JSON names of the fields of struct v.
func knownKeys(v any) map[string]bool {
	t := reflect.TypeOf(v)
	out := map[string]bool{}
	for i := 0; i < t.NumField(); i++ {
		name, _, _ := strings.Cut(t.Field(i).Tag.Get("json"), ",")
		if name == "" {
			name = t.Field(i).Name
		}
		if name != "-" {
			out[name] = true
		}
	}
	return out
}

var (
	laneKeys = knownKeys(Lane{})
	hookKeys = knownKeys(Webhook{})
)

// unknownOf returns the keys of JSON object raw that known does not list.
func unknownOf(raw json.RawMessage, known map[string]bool) map[string]json.RawMessage {
	var m map[string]json.RawMessage
	if json.Unmarshal(raw, &m) != nil {
		return nil
	}
	for k := range m {
		if known[k] {
			delete(m, k)
		}
	}
	return m
}

// withUnknown adds the extra keys to JSON object obj; keys obj has win.
func withUnknown(obj []byte, extra map[string]json.RawMessage) []byte {
	if len(extra) == 0 {
		return obj
	}
	var m map[string]json.RawMessage
	if json.Unmarshal(obj, &m) != nil {
		return obj
	}
	for k, v := range extra {
		if _, ok := m[k]; !ok {
			m[k] = v
		}
	}
	b, err := json.Marshal(m)
	if err != nil {
		return obj
	}
	return b
}

// keepLanes marshals lanes, keeping the unknown fields of the stored lane
// of the same camera.
func keepLanes(old string, lanes []Lane) []byte {
	var stored []json.RawMessage
	_ = json.Unmarshal([]byte(old), &stored)
	extra := map[[2]any]map[string]json.RawMessage{}
	for _, raw := range stored {
		var l Lane
		if json.Unmarshal(raw, &l) == nil {
			if u := unknownOf(raw, laneKeys); len(u) > 0 {
				extra[[2]any{l.DeviceID, l.Channel}] = u
			}
		}
	}
	out := make([]json.RawMessage, 0, len(lanes))
	for _, l := range lanes {
		b, _ := json.Marshal(l)
		out = append(out, withUnknown(b, extra[[2]any{l.DeviceID, l.Channel}]))
	}
	b, _ := json.Marshal(out)
	return b
}

// keepHook marshals w, keeping the unknown fields of the stored webhook.
func keepHook(old string, w *Webhook) string {
	if w == nil {
		return ""
	}
	b, _ := json.Marshal(w)
	if old != "" {
		b = withUnknown(b, unknownOf(json.RawMessage(old), hookKeys))
	}
	return string(b)
}
