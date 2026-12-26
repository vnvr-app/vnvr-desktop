package rpc

import (
	"bufio"
	"bytes"
	"context"
	"crypto/subtle"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net"
	"sync"
	"sync/atomic"
	"time"
)

// MaxMessageSize bounds one incoming line.
const MaxMessageSize = 16 << 20 // room for image.save (a 4K JPEG in base64)

// Handler serves one method. A returned *Error goes to the client as is; any
// other error becomes "Internal error" and is logged (callers must not put
// secrets into errors in the first place, but logs are redacted anyway).
type Handler func(ctx context.Context, s *Session, params json.RawMessage) (any, error)

// ServerOptions configures a Server.
type ServerOptions struct {
	// Token is the local token every connection must present in hello.
	Token string
	// CoreVersion and Role are returned by hello.
	CoreVersion string
	Role        string
	Logger      *slog.Logger
	// MaxInflight bounds concurrent calls per connection (default 8).
	MaxInflight int
	// WriteTimeout drops a client that stops reading (default 10 s).
	WriteTimeout time.Duration
}

// Server is a newline-delimited JSON-RPC 2.0 server. The first message on a
// connection must be hello with the local token, or the connection is closed.
type Server struct {
	opt      ServerOptions
	log      *slog.Logger
	handlers map[string]Handler

	role atomic.Value // string: the role hello reports

	mu        sync.Mutex
	sessions  map[uint64]*Session
	listeners []net.Listener
	closed    bool
	nextID    atomic.Uint64
	wg        sync.WaitGroup
	ctx       context.Context
	cancel    context.CancelFunc
}

// NewServer returns a server; register handlers before Serve.
func NewServer(opt ServerOptions) *Server {
	if opt.Logger == nil {
		opt.Logger = slog.New(slog.DiscardHandler)
	}
	if opt.MaxInflight <= 0 {
		opt.MaxInflight = 8
	}
	if opt.WriteTimeout <= 0 {
		opt.WriteTimeout = 10 * time.Second
	}
	if opt.Role == "" {
		opt.Role = "standalone"
	}
	ctx, cancel := context.WithCancel(context.Background())
	return newServer(opt, ctx, cancel)
}

func newServer(opt ServerOptions, ctx context.Context, cancel context.CancelFunc) *Server {
	s := &Server{
		opt:      opt,
		log:      opt.Logger,
		handlers: map[string]Handler{},
		sessions: map[uint64]*Session{},
		ctx:      ctx,
		cancel:   cancel,
	}
	s.role.Store(opt.Role)
	return s
}

// SetRole changes the role reported by hello (remote access changes it).
func (s *Server) SetRole(role string) { s.role.Store(role) }

// Role is the role hello reports.
func (s *Server) Role() string { return s.role.Load().(string) }

// Handle registers a method. Not safe to call after Serve starts.
func (s *Server) Handle(method string, h Handler) { s.handlers[method] = h }

// Serve accepts connections until the listener is closed or Close is called.
func (s *Server) Serve(l net.Listener) error {
	s.mu.Lock()
	if s.closed {
		s.mu.Unlock()
		return net.ErrClosed
	}
	s.listeners = append(s.listeners, l)
	s.mu.Unlock()
	for {
		c, err := l.Accept()
		if err != nil {
			s.mu.Lock()
			closed := s.closed
			s.mu.Unlock()
			if closed || errors.Is(err, net.ErrClosed) {
				return nil
			}
			var ne net.Error
			if errors.As(err, &ne) && ne.Timeout() {
				time.Sleep(50 * time.Millisecond)
				continue
			}
			return err
		}
		sess := s.newSession(c)
		if sess == nil {
			c.Close()
			continue
		}
		s.wg.Add(1)
		go func() {
			defer s.wg.Done()
			sess.run()
		}()
	}
}

// LocalClients counts the authenticated connections of apps on this computer.
func (s *Server) LocalClients() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	n := 0
	for _, x := range s.sessions {
		if x.copt == nil && x.authed.Load() {
			n++
		}
	}
	return n
}

// Notify sends a notification to every authenticated connection.
func (s *Server) Notify(method string, params any) {
	s.mu.Lock()
	list := make([]*Session, 0, len(s.sessions))
	for _, x := range s.sessions {
		list = append(list, x)
	}
	s.mu.Unlock()
	for _, x := range list {
		if !x.authed.Load() {
			continue
		}
		if x.copt != nil {
			if x.copt.Filter == nil {
				continue
			}
			p, ok := x.copt.Filter(method, params)
			if !ok {
				continue
			}
			_ = x.Notify(method, p)
			continue
		}
		_ = x.Notify(method, params)
	}
}

// ConnOptions configure a connection served with ServeConn: a remote
// session that is authenticated already (docs/reference/hub-protocol.md).
type ConnOptions struct {
	// Hello answers the hello call (the token is not checked).
	Hello func(params json.RawMessage) (any, error)
	// Guard runs before every other call; an error is returned to the client
	// and no handler runs. Required.
	Guard func(method string, params json.RawMessage) error
	// Handlers replace the server's handlers of the same name for this
	// connection (e.g. live.open answering without a local URL).
	Handlers map[string]Handler
	// Filter decides which broadcast notifications reach this connection
	// and may rewrite them. Nil: none.
	Filter func(method string, params any) (any, bool)
}

// WebOptions configure a connection from the web interface: its HTTP session
// was checked already, so hello needs no local token. It is not a remote
// session: it manages this installation, within what Guard allows.
type WebOptions struct {
	Actor Actor
	// Guard runs before every call but hello. Required.
	Guard func(method string, params json.RawMessage) error
	// Confirm consumes the administrator password typed again for method,
	// or reports that it is needed. A handler asks through Session.Confirm
	// when only its parameters tell that a call needs it.
	Confirm func(method string) error
	// Rewrite adapts a result for a browser (media addresses). Optional.
	Rewrite func(result any) any
}

// ServeWeb serves one connection of the web interface until it closes.
func (s *Server) ServeWeb(c net.Conn, o WebOptions) {
	if o.Guard == nil {
		panic("rpc: ServeWeb without a guard")
	}
	sess := s.newSession(c)
	if sess == nil {
		c.Close()
		return
	}
	sess.web = &o
	sess.SetActor(o.Actor)
	s.wg.Add(1)
	defer s.wg.Done()
	sess.run()
}

// Wrap replaces the handler of method with wrap(current). Not safe after Serve starts.
func (s *Server) Wrap(method string, wrap func(Handler) Handler) {
	if h := s.handlers[method]; h != nil {
		s.handlers[method] = wrap(h)
	}
}

// Methods lists the registered methods.
func (s *Server) Methods() []string {
	out := make([]string, 0, len(s.handlers))
	for m := range s.handlers {
		out = append(out, m)
	}
	return out
}

// Handler returns the handler registered for method, or nil.
func (s *Server) Handler(method string) Handler { return s.handlers[method] }

// ServeConn serves one pre-authenticated connection until it closes and
// returns its session (already closed by then). It returns at once with a
// nil session if the server is closed.
func (s *Server) ServeConn(c net.Conn, o ConnOptions, started func(*Session)) {
	if o.Guard == nil {
		panic("rpc: ServeConn without a guard")
	}
	sess := s.newSession(c)
	if sess == nil {
		c.Close()
		return
	}
	sess.copt = &o
	if started != nil {
		started(sess)
	}
	s.wg.Add(1)
	defer s.wg.Done()
	sess.run()
}

// Close stops listening, closes every connection and waits for handlers.
func (s *Server) Close() error {
	s.mu.Lock()
	if s.closed {
		s.mu.Unlock()
		return nil
	}
	s.closed = true
	for _, l := range s.listeners {
		l.Close()
	}
	list := make([]*Session, 0, len(s.sessions))
	for _, x := range s.sessions {
		list = append(list, x)
	}
	s.mu.Unlock()
	s.cancel()
	for _, x := range list {
		x.close()
	}
	s.wg.Wait()
	return nil
}

func (s *Server) newSession(c net.Conn) *Session {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed {
		return nil
	}
	ctx, cancel := context.WithCancel(s.ctx)
	x := &Session{
		ID:     s.nextID.Add(1),
		srv:    s,
		conn:   c,
		ctx:    ctx,
		cancel: cancel,
		out:    make(chan []byte, 256),
		done:   make(chan struct{}),
		sem:    make(chan struct{}, s.opt.MaxInflight),
	}
	s.sessions[x.ID] = x
	return x
}

// Session is one client connection.
type Session struct {
	ID uint64

	srv    *Server
	conn   net.Conn
	ctx    context.Context
	cancel context.CancelFunc
	out    chan []byte
	done   chan struct{}
	sem    chan struct{}
	authed atomic.Bool
	copt   *ConnOptions // set for remote connections
	web    *WebOptions  // set for connections of the web interface
	actor  atomic.Value // *Actor

	closeOnce sync.Once
	mu        sync.Mutex
	onClose   []func()
	inflight  sync.WaitGroup
}

// Confirm asks the web interface for the administrator password again before
// a call of method hands data or access to somewhere new: a signed-in browser
// left open must not be enough for that. Other connections are never asked.
func (x *Session) Confirm(method string) error {
	if x == nil || x.web == nil {
		return nil
	}
	if x.web.Confirm == nil {
		return NewError(CodeForbidden, "Not available in the web interface")
	}
	return x.web.Confirm(method)
}

// Context is canceled when the connection closes.
func (x *Session) Context() context.Context { return x.ctx }

// OnClose registers f to run once after the connection closes and every call
// on it has returned.
func (x *Session) OnClose(f func()) {
	x.mu.Lock()
	defer x.mu.Unlock()
	x.onClose = append(x.onClose, f)
}

// Notify sends a notification to this connection only.
func (x *Session) Notify(method string, params any) error {
	b, err := json.Marshal(Notification{JSONRPC: "2.0", Method: method, Params: params})
	if err != nil {
		return err
	}
	return x.send(b, false)
}

var errSlowClient = errors.New("client not reading")

// send queues one line. Notifications never block: a client too slow to keep a
// 256-message queue is dropped. Responses wait for room until the connection dies.
func (x *Session) send(b []byte, block bool) error {
	b = append(b, '\n')
	if block {
		select {
		case x.out <- b:
			return nil
		case <-x.done:
			return net.ErrClosed
		}
	}
	select {
	case x.out <- b:
		return nil
	case <-x.done:
		return net.ErrClosed
	default:
		x.srv.log.Warn("rpc: dropping slow client", "session", x.ID)
		x.close()
		return errSlowClient
	}
}

func (x *Session) close() {
	x.closeOnce.Do(func() {
		x.cancel()
		close(x.done)
		x.conn.Close()
	})
}

func (x *Session) writer() {
	for {
		select {
		case b := <-x.out:
			_ = x.conn.SetWriteDeadline(time.Now().Add(x.srv.opt.WriteTimeout))
			if _, err := x.conn.Write(b); err != nil {
				x.close()
				return
			}
		case <-x.done:
			return
		}
	}
}

func (x *Session) run() {
	log := x.srv.log
	go x.writer()
	defer func() {
		x.close()
		x.inflight.Wait()
		x.srv.mu.Lock()
		delete(x.srv.sessions, x.ID)
		x.srv.mu.Unlock()
		x.mu.Lock()
		fs := x.onClose
		x.onClose = nil
		x.mu.Unlock()
		for _, f := range fs {
			f()
		}
		log.Debug("rpc: connection closed", "session", x.ID)
	}()

	r := bufio.NewReaderSize(x.conn, 64<<10)
	for {
		line, err := readLine(r)
		if err != nil {
			if errors.Is(err, errTooLong) {
				x.replyError(nil, NewError(CodeInvalidRequest, "Message too large"))
				x.flushAndClose()
			}
			return
		}
		line = bytes.TrimSpace(line)
		if len(line) == 0 {
			continue
		}
		if line[0] == '[' {
			x.replyError(nil, NewError(CodeInvalidRequest, "Batch requests are not supported"))
			if !x.authed.Load() {
				x.flushAndClose()
				return
			}
			continue
		}
		var req Request
		if err := json.Unmarshal(line, &req); err != nil {
			x.replyError(nil, NewError(CodeParseError, "Parse error"))
			if !x.authed.Load() {
				x.flushAndClose()
				return
			}
			continue
		}
		if req.JSONRPC != "2.0" || req.Method == "" {
			x.replyError(req.ID, NewError(CodeInvalidRequest, "Invalid request"))
			if !x.authed.Load() {
				x.flushAndClose()
				return
			}
			continue
		}
		if req.Method == MethodHello && x.copt != nil {
			res, err := x.copt.Hello(req.Params)
			if err != nil {
				var re *Error
				if !errors.As(err, &re) {
					re = ErrInternal
				}
				x.replyError(req.ID, re)
				x.flushAndClose()
				return
			}
			x.authed.Store(true)
			x.reply(req.ID, res)
			continue
		}
		if req.Method == MethodHello && x.web != nil {
			x.authed.Store(true)
			x.reply(req.ID, HelloResult{Proto: ProtocolVersion, CoreVersion: x.srv.opt.CoreVersion, Role: x.srv.Role()})
			continue
		}
		if req.Method == MethodHello {
			if !x.hello(&req) {
				x.flushAndClose()
				return
			}
			continue
		}
		if !x.authed.Load() {
			log.Info("rpc: call before hello rejected", "session", x.ID, "method", req.Method)
			x.replyError(req.ID, ErrUnauthorized)
			x.flushAndClose()
			return
		}
		h, ok := x.srv.handlers[req.Method]
		if x.copt != nil {
			if err := x.copt.Guard(req.Method, req.Params); err != nil {
				var re *Error
				if !errors.As(err, &re) {
					re = NewError(CodeForbidden, "Not allowed")
				}
				x.replyError(req.ID, re)
				continue
			}
			if oh, ok2 := x.copt.Handlers[req.Method]; ok2 {
				h, ok = oh, true
			}
		}
		if x.web != nil {
			if err := x.web.Guard(req.Method, req.Params); err != nil {
				var re *Error
				if !errors.As(err, &re) {
					re = NewError(CodeForbidden, "Not allowed")
				}
				x.replyError(req.ID, re)
				continue
			}
		}
		if !ok {
			x.replyError(req.ID, NewError(CodeMethodNotFound, "Method not found"))
			continue
		}
		select {
		case x.sem <- struct{}{}:
		case <-x.done:
			return
		}
		x.inflight.Add(1)
		go func(req Request) {
			defer func() { <-x.sem; x.inflight.Done() }()
			x.call(h, &req)
		}(req)
	}
}

// flushAndClose gives the writer a moment to send queued replies, then closes.
func (x *Session) flushAndClose() {
	deadline := time.Now().Add(time.Second)
	for len(x.out) > 0 && time.Now().Before(deadline) {
		time.Sleep(5 * time.Millisecond)
	}
	time.Sleep(10 * time.Millisecond)
	x.close()
}

func (x *Session) hello(req *Request) bool {
	var p HelloParams
	if err := DecodeParams(req.Params, &p); err != nil || len(p.Token) != len(x.srv.opt.Token) ||
		subtle.ConstantTimeCompare([]byte(p.Token), []byte(x.srv.opt.Token)) != 1 {
		x.srv.log.Warn("rpc: hello with a wrong token", "session", x.ID)
		x.replyError(req.ID, ErrUnauthorized)
		return false
	}
	if p.Proto != ProtocolVersion {
		x.replyError(req.ID, NewError(CodeInvalid, "Unsupported protocol version"))
		return false
	}
	x.authed.Store(true)
	x.srv.log.Info("rpc: client connected", "session", x.ID, "client", truncate(p.Client, 64))
	x.reply(req.ID, HelloResult{Proto: ProtocolVersion, CoreVersion: x.srv.opt.CoreVersion, Role: x.srv.Role()})
	return true
}

func (x *Session) call(h Handler, req *Request) {
	start := time.Now()
	res, err := safeCall(h, x, req.Params)
	log := x.srv.log
	if err != nil {
		var re *Error
		if !errors.As(err, &re) {
			log.Error("rpc: handler failed", "session", x.ID, "method", req.Method, "err", Redact(err.Error()))
			re = ErrInternal
		} else {
			log.Debug("rpc: call", "session", x.ID, "method", req.Method, "code", re.Code, "ms", time.Since(start).Milliseconds())
		}
		x.replyError(req.ID, re)
		return
	}
	log.Debug("rpc: call", "session", x.ID, "method", req.Method, "ms", time.Since(start).Milliseconds())
	if x.web != nil && x.web.Rewrite != nil {
		res = x.web.Rewrite(res)
	}
	x.reply(req.ID, res)
}

func safeCall(h Handler, x *Session, params json.RawMessage) (res any, err error) {
	defer func() {
		if r := recover(); r != nil {
			x.srv.log.Error("rpc: handler panic", "session", x.ID)
			res, err = nil, ErrInternal
		}
	}()
	return h(x.ctx, x, params)
}

func (x *Session) reply(id *json.RawMessage, result any) {
	if id == nil {
		return // notification from the client: no response
	}
	if result == nil {
		result = struct{}{}
	}
	rb, err := json.Marshal(result)
	if err != nil {
		x.replyError(id, ErrInternal)
		return
	}
	b, _ := json.Marshal(Response{JSONRPC: "2.0", ID: *id, Result: rb})
	_ = x.send(b, true)
}

func (x *Session) replyError(id *json.RawMessage, e *Error) {
	rid := json.RawMessage("null")
	if id != nil {
		rid = *id
	}
	b, _ := json.Marshal(Response{JSONRPC: "2.0", ID: rid, Error: e})
	_ = x.send(b, true)
}

var errTooLong = errors.New("message too long")

func readLine(r *bufio.Reader) ([]byte, error) {
	var buf []byte
	for {
		chunk, isPrefix, err := r.ReadLine()
		if err != nil {
			if err == io.EOF && len(buf) > 0 {
				return buf, nil
			}
			return nil, err
		}
		buf = append(buf, chunk...)
		if len(buf) > MaxMessageSize {
			return nil, errTooLong
		}
		if !isPrefix {
			return buf, nil
		}
	}
}

func truncate(s string, n int) string {
	if len(s) > n {
		return s[:n]
	}
	return s
}
