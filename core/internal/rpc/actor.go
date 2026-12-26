package rpc

// Actor is who makes the calls of a session; the audit log records it.
type Actor struct {
	// Kind is ActorLocal (the UI on this computer), ActorRemote (a client
	// paired with this Hub), ActorWeb (the web interface) or ActorSystem (vnvr-core itself).
	Kind string `json:"kind"`
	ID   string `json:"id,omitempty"`   // remote: the client id
	Name string `json:"name,omitempty"` // remote: the client's name
}

// Actor kinds.
const (
	ActorLocal  = "local"
	ActorRemote = "remote"
	ActorWeb    = "web" // the web interface; ID is the browser's address
	ActorSystem = "system"
)

// SetActor marks the session's calls as made by a (remote sessions set it
// when they start). Sessions without one are local.
func (x *Session) SetActor(a Actor) { x.actor.Store(&a) }

// Actor returns who makes this session's calls.
func (x *Session) Actor() Actor {
	if x == nil {
		return Actor{Kind: ActorSystem}
	}
	if a, ok := x.actor.Load().(*Actor); ok && a != nil {
		return *a
	}
	return Actor{Kind: ActorLocal}
}

// Remote reports whether the session is a remote (Hub) connection.
func (x *Session) Remote() bool { return x != nil && x.copt != nil }

// Web reports whether the session is a browser on the web interface.
func (x *Session) Web() bool { return x != nil && x.web != nil }
