//! Connection to vnvr-core: newline-delimited JSON-RPC 2.0 over a named pipe
//! (Windows) or a unix socket (macOS/Linux), authenticated with the local token.
//! See docs/reference/local-rpc.md. The webview never sees the token.
//!
//! Finding the core: the shell first connects to whatever core is already
//! listening (the Windows service, or one started by hand in development).
//! On macOS/Linux, when none answers and the bundle ships `vnvr-core` beside
//! the app executable (`bundle.externalBin`), the shell starts it as a child
//! process with the same data directory and stops it when the app quits.

use std::collections::HashMap;
use std::path::{Path, PathBuf};
use std::sync::atomic::{AtomicBool, AtomicU64, Ordering};
use std::sync::Arc;
use std::time::Duration;

use serde::Serialize;
use serde_json::{json, Value};
use tauri::{AppHandle, Emitter};
use tokio::io::{AsyncBufReadExt, AsyncRead, AsyncWrite, AsyncWriteExt, BufReader};
use tokio::sync::{oneshot, Mutex};

pub const PROTO: u64 = 1;
const CLIENT: &str = concat!("vnvr-desktop/", env!("CARGO_PKG_VERSION"));
const CALL_TIMEOUT: Duration = Duration::from_secs(30);
/// Calls that reach a device may first open a vendor P2P tunnel over the
/// internet: the core retries its handshake (3 × 10 s) before the driver call
/// itself, so they get longer than [`CALL_TIMEOUT`].
const DEVICE_CALL_TIMEOUT: Duration = Duration::from_secs(120);
const DEVICE_METHODS: &[&str] = &[
    "devices.add",
    "devices.refresh",
    "diag.report",
    "live.open",
    "snapshot.get",
    "recordings.search",
    "playback.open",
    "recording.open",
    "clip.start",
    "security.report",
    "security.fix",
    "ptz.move",
    "ptz.preset.goto",
    "site.field.check",
    "site.field.diagnose",
    "site.field.audit",
    "site.field.ping",
    "site.field.ports",
    "site.field.trace",
    "site.field.connect",
    "site.field.clockSync",
    "site.field.password",
    "site.field.network",
    "site.field.viewer",
];

/// How long the shell waits for the core's answer to `method`.
fn call_timeout(method: &str) -> Duration {
    // A backup is downloaded from the user's storage before this answers.
    if method == "backup.fetch" {
        return Duration::from_secs(3600);
    }
    if method == "backup.connect" || method == "backup.remoteFiles" {
        return DEVICE_CALL_TIMEOUT;
    }
    if DEVICE_METHODS.contains(&method) { DEVICE_CALL_TIMEOUT } else { CALL_TIMEOUT }
}
const HELLO_TIMEOUT: Duration = Duration::from_secs(5);
/// How long a core the shell started may take to listen (go2rtc starts first).
#[cfg(unix)]
const START_TIMEOUT: Duration = Duration::from_secs(20);

/// Event carrying core notifications to the webview: `{method, params}`.
pub const NOTIFY_EVENT: &str = "core://notify";

/// Code for errors raised by the shell itself (the core was not reached).
/// `message` is an English sentence the UI can pass to `t()`.
pub const CODE_UNAVAILABLE: i64 = -1;

#[derive(Debug, Clone, Serialize)]
pub struct RpcError {
    pub code: i64,
    pub message: String,
    /// Parameters for the placeholders in `message` (an English key the UI
    /// passes to `t()`), when the core sends them.
    #[serde(skip_serializing_if = "Option::is_none")]
    pub data: Option<Value>,
}

impl RpcError {
    fn unavailable(message: &str) -> Self {
        Self { code: CODE_UNAVAILABLE, message: message.to_owned(), data: None }
    }
}

const MSG_NOT_RUNNING: &str = "Cannot reach the VNVR service.";
const MSG_LOST: &str = "Lost the connection to the VNVR service.";
const MSG_TIMEOUT: &str = "The VNVR service did not answer in time.";
const MSG_NO_TOKEN: &str = "Cannot read the access token of the VNVR service.";
const MSG_UPDATING: &str = "VNVR is installing an update.";
#[cfg(target_os = "macos")]
const MSG_NOT_CORE: &str = "Another program is using the socket of the VNVR service.";
#[cfg(unix)]
const MSG_STOP_FAILED: &str = "Could not stop the VNVR service for the update.";

type Reply = Result<Value, RpcError>;
type Pending = Arc<std::sync::Mutex<HashMap<u64, oneshot::Sender<Reply>>>>;
type Reader = Box<dyn AsyncRead + Send + Unpin>;
type Writer = Box<dyn AsyncWrite + Send + Unpin>;

struct Conn {
    writer: Writer,
    pending: Pending,
    alive: Arc<AtomicBool>,
    hello: Value,
}

/// One shared connection, opened on first use and reopened after it drops.
pub struct CoreLink {
    app: AppHandle,
    conn: Mutex<Option<Conn>>,
    next_id: AtomicU64,
    /// Set while an update replaces the core: no connection, no start.
    held: AtomicBool,
    /// The bundled core this shell started, if any.
    #[cfg(unix)]
    child: std::sync::Mutex<Option<std::process::Child>>,
}

impl CoreLink {
    pub fn new(app: AppHandle) -> Self {
        Self {
            app,
            conn: Mutex::new(None),
            next_id: AtomicU64::new(1),
            held: AtomicBool::new(false),
            #[cfg(unix)]
            child: std::sync::Mutex::new(None),
        }
    }

    /// Sends one request and waits for its answer. `hello` is answered from the
    /// handshake the shell already did with the token.
    pub async fn call(&self, method: &str, params: Value) -> Reply {
        let mut guard = self.conn.lock().await;
        if guard.as_ref().is_none_or(|c| !c.alive.load(Ordering::SeqCst)) {
            *guard = Some(self.connect().await?);
        }
        let conn = guard.as_mut().expect("connection was just set");
        if method == "hello" {
            return Ok(conn.hello.clone());
        }

        let id = self.next_id.fetch_add(1, Ordering::SeqCst);
        let rx = send(conn, id, method, params).await?;
        let pending = conn.pending.clone();
        drop(guard); // let other calls go out while this one waits

        wait(rx, &pending, id, call_timeout(method)).await
    }

    /// Closes the connection; the next call opens a new one.
    pub async fn drop_connection(&self) {
        *self.conn.lock().await = None;
    }

    /// Opens a new connection on the next call (to reach a core that replaced
    /// the one this shell talked to).
    pub async fn reconnect(&self) {
        self.drop_connection().await;
    }

    /// Stops whichever core is running, even one asked to keep running for
    /// recording, so that an update replaces its binary; until [`Self::resume`]
    /// no call connects or starts one. Waits for it to exit (SIGTERM, then
    /// SIGKILL after 10 s). macOS: a core this shell did not start (the
    /// LaunchAgent's, or one an earlier app left running) is found through the
    /// peer of its socket and must be a `vnvr-core` executable.
    #[cfg(unix)]
    pub async fn stop_for_update(&self) -> Result<(), String> {
        self.held.store(true, Ordering::SeqCst);
        self.drop_connection().await;
        let child = self.child.lock().unwrap().take();
        let dir = data_dir();
        tokio::task::spawn_blocking(move || stop_core(child, dir.as_deref()))
            .await
            .map_err(|e| e.to_string())?
            .map_err(str::to_owned)
    }

    /// Lets calls connect (and start the core) again.
    pub fn resume(&self) {
        self.held.store(false, Ordering::SeqCst);
    }

    async fn connect(&self) -> Result<Conn, RpcError> {
        if self.held.load(Ordering::SeqCst) {
            return Err(RpcError::unavailable(MSG_UPDATING));
        }
        let dir = data_dir().ok_or_else(|| RpcError::unavailable(MSG_NOT_RUNNING))?;
        let (reader, writer) = match open(&dir).await {
            Ok(rw) => rw,
            Err(_) => self.start_bundled(&dir).await?,
        };
        let token = read_token(&dir).ok_or_else(|| RpcError::unavailable(MSG_NO_TOKEN))?;

        let pending: Pending = Arc::default();
        let alive = Arc::new(AtomicBool::new(true));
        tokio::spawn(read_loop(reader, pending.clone(), alive.clone(), self.app.clone()));

        let mut conn = Conn { writer, pending, alive, hello: Value::Null };
        let id = self.next_id.fetch_add(1, Ordering::SeqCst);
        let rx = send(&mut conn, id, "hello", json!({ "proto": PROTO, "client": CLIENT, "token": token })).await?;
        conn.hello = wait(rx, &conn.pending, id, HELLO_TIMEOUT).await?;
        Ok(conn)
    }

    /// No core answered: start the bundled one (unless one we started is still
    /// coming up) and wait for its socket.
    #[cfg(unix)]
    async fn start_bundled(&self, dir: &Path) -> Result<(Reader, Writer), RpcError> {
        let not_running = || RpcError::unavailable(MSG_NOT_RUNNING);
        {
            let mut child = self.child.lock().unwrap();
            let starting = child.as_mut().is_some_and(|c| matches!(c.try_wait(), Ok(None)));
            if !starting {
                let exe = std::env::current_exe().ok().and_then(|e| bundled_core(&e)).ok_or_else(not_running)?;
                *child = Some(spawn_core(&exe, dir).map_err(|_| not_running())?);
            }
        }
        let deadline = tokio::time::Instant::now() + START_TIMEOUT;
        loop {
            if let Ok(rw) = open(dir).await {
                return Ok(rw);
            }
            let exited = self.child.lock().unwrap().as_mut().is_none_or(|c| !matches!(c.try_wait(), Ok(None)));
            if exited || tokio::time::Instant::now() >= deadline {
                return Err(not_running());
            }
            tokio::time::sleep(Duration::from_millis(200)).await;
        }
    }

    /// Windows: the installer runs vnvr-core as a service; the shell never starts it.
    #[cfg(windows)]
    async fn start_bundled(&self, _dir: &Path) -> Result<(Reader, Writer), RpcError> {
        Err(RpcError::unavailable(MSG_NOT_RUNNING))
    }

    /// Stops the core this shell started (SIGTERM, so it removes its token and
    /// stops go2rtc), waiting up to 5 s before killing it. Called on app exit.
    pub fn shutdown(&self) {
        #[cfg(unix)]
        if let Some(mut child) = self.child.lock().unwrap().take() {
            if !matches!(child.try_wait(), Ok(None)) {
                return;
            }
            // Recording on this computer is on: leave the core running.
            if data_dir().is_some_and(|d| keep_running(&d)) {
                return;
            }
            if let Ok(pid) = i32::try_from(child.id()) {
                // SAFETY: plain kill(2) on our own child's pid.
                unsafe { libc::kill(pid, libc::SIGTERM) };
            }
            let deadline = std::time::Instant::now() + Duration::from_secs(5);
            while std::time::Instant::now() < deadline {
                if !matches!(child.try_wait(), Ok(None)) {
                    return;
                }
                std::thread::sleep(Duration::from_millis(100));
            }
            let _ = child.kill();
            let _ = child.wait();
        }
    }
}

#[cfg(unix)]
fn stop_core(child: Option<std::process::Child>, dir: Option<&Path>) -> Result<(), &'static str> {
    if let Some(mut c) = child {
        if matches!(c.try_wait(), Ok(None)) {
            let pid = i32::try_from(c.id()).map_err(|_| MSG_STOP_FAILED)?;
            terminate(pid, || !matches!(c.try_wait(), Ok(None)));
            let _ = c.wait();
        }
    }
    #[cfg(target_os = "macos")]
    if let Some(pid) = dir.and_then(|d| peer_pid(&d.join("core.sock"))) {
        if !is_core(pid) {
            return Err(MSG_NOT_CORE);
        }
        // SAFETY: kill(2) with signal 0 only checks that the process exists.
        let gone = || unsafe { libc::kill(pid, 0) } != 0;
        terminate(pid, gone);
        if !gone() {
            return Err(MSG_STOP_FAILED);
        }
    }
    #[cfg(not(target_os = "macos"))]
    let _ = dir;
    Ok(())
}

/// SIGTERM, wait up to 10 s for `gone`, then SIGKILL and wait 2 s more.
#[cfg(unix)]
fn terminate(pid: i32, mut gone: impl FnMut() -> bool) {
    for (sig, wait) in [(libc::SIGTERM, 10), (libc::SIGKILL, 2)] {
        // SAFETY: plain kill(2) on a vnvr-core pid.
        unsafe { libc::kill(pid, sig) };
        let deadline = std::time::Instant::now() + Duration::from_secs(wait);
        while std::time::Instant::now() < deadline {
            if gone() {
                return;
            }
            std::thread::sleep(Duration::from_millis(100));
        }
    }
}

/// The pid of the process listening on the unix socket, if one does.
#[cfg(target_os = "macos")]
fn peer_pid(sock: &Path) -> Option<i32> {
    use std::os::fd::AsRawFd;
    let s = std::os::unix::net::UnixStream::connect(sock).ok()?;
    let mut pid: libc::pid_t = 0;
    let mut len = std::mem::size_of::<libc::pid_t>() as libc::socklen_t;
    // SAFETY: getsockopt(2) writes at most `len` bytes into `pid`.
    let r = unsafe { libc::getsockopt(s.as_raw_fd(), libc::SOL_LOCAL, libc::LOCAL_PEERPID, (&raw mut pid).cast(), &mut len) };
    (r == 0 && pid > 0).then_some(pid)
}

/// Whether `pid` runs an executable named `vnvr-core`.
#[cfg(target_os = "macos")]
fn is_core(pid: i32) -> bool {
    let mut buf = [0u8; libc::PROC_PIDPATHINFO_MAXSIZE as usize];
    // SAFETY: proc_pidpath writes at most `buf.len()` bytes.
    let n = unsafe { libc::proc_pidpath(pid, buf.as_mut_ptr().cast(), buf.len() as u32) };
    n > 0 && Path::new(std::str::from_utf8(&buf[..n as usize]).unwrap_or_default()).file_name().is_some_and(|f| f == "vnvr-core")
}

/// The core asks to be left running when the app quits (recording on this
/// computer is on) with a flag file in its data directory.
pub fn keep_running(dir: &Path) -> bool {
    dir.join("keep-running").is_file()
}

/// `vnvr-core` beside the app executable: where Tauri puts `bundle.externalBin`
/// (`VNVR.app/Contents/MacOS/`). Absent in `tauri dev`, so development keeps
/// using a core started by hand.
#[cfg(unix)]
pub fn bundled_core(app_exe: &Path) -> Option<PathBuf> {
    let p = app_exe.parent()?.join("vnvr-core");
    p.is_file().then_some(p)
}

#[cfg(unix)]
fn spawn_core(exe: &Path, dir: &Path) -> std::io::Result<std::process::Child> {
    use std::process::{Command, Stdio};
    std::fs::create_dir_all(dir)?;
    // It logs to <dataDir>/logs/core.log; go2rtc is found beside it.
    Command::new(exe)
        .arg("--data-dir")
        .arg(dir)
        .arg("--log-file")
        .stdin(Stdio::null())
        .stdout(Stdio::null())
        .stderr(Stdio::null())
        .spawn()
}

async fn send(conn: &mut Conn, id: u64, method: &str, params: Value) -> Result<oneshot::Receiver<Reply>, RpcError> {
    let (tx, rx) = oneshot::channel();
    conn.pending.lock().unwrap().insert(id, tx);
    let mut line = json!({ "jsonrpc": "2.0", "id": id, "method": method, "params": params }).to_string();
    line.push('\n');
    let written = async {
        conn.writer.write_all(line.as_bytes()).await?;
        conn.writer.flush().await
    }
    .await;
    if written.is_err() {
        conn.alive.store(false, Ordering::SeqCst);
        conn.pending.lock().unwrap().remove(&id);
        return Err(RpcError::unavailable(MSG_LOST));
    }
    Ok(rx)
}

async fn wait(rx: oneshot::Receiver<Reply>, pending: &Pending, id: u64, timeout: Duration) -> Reply {
    match tokio::time::timeout(timeout, rx).await {
        Ok(Ok(reply)) => reply,
        Ok(Err(_)) => Err(RpcError::unavailable(MSG_LOST)),
        Err(_) => {
            pending.lock().unwrap().remove(&id);
            Err(RpcError::unavailable(MSG_TIMEOUT))
        }
    }
}

/// Routes answers to their callers and notifications to the webview until the
/// connection closes; then fails every call still waiting.
async fn read_loop(reader: Reader, pending: Pending, alive: Arc<AtomicBool>, app: AppHandle) {
    let mut lines = BufReader::new(reader).lines();
    while let Ok(Some(line)) = lines.next_line().await {
        let Ok(msg) = serde_json::from_str::<Value>(&line) else { continue };
        match parse_message(msg) {
            Message::Reply(id, reply) => {
                if let Some(tx) = pending.lock().unwrap().remove(&id) {
                    let _ = tx.send(reply);
                }
            }
            Message::Notify(payload) => {
                let _ = app.emit(NOTIFY_EVENT, payload);
            }
            Message::Ignore => {}
        }
    }
    alive.store(false, Ordering::SeqCst);
    for (_, tx) in pending.lock().unwrap().drain() {
        let _ = tx.send(Err(RpcError::unavailable(MSG_LOST)));
    }
}

#[derive(Debug)]
pub enum Message {
    Reply(u64, Reply),
    Notify(Value),
    Ignore,
}

/// Classifies one JSON-RPC message from the core.
pub fn parse_message(mut msg: Value) -> Message {
    if let Some(id) = msg.get("id").and_then(Value::as_u64) {
        if let Some(err) = msg.get("error") {
            let code = err.get("code").and_then(Value::as_i64).unwrap_or(0);
            let message = err.get("message").and_then(Value::as_str).unwrap_or("Unknown error.").to_owned();
            let data = err.get("data").filter(|d| d.is_object()).cloned();
            return Message::Reply(id, Err(RpcError { code, message, data }));
        }
        return Message::Reply(id, Ok(msg.get_mut("result").map(Value::take).unwrap_or(Value::Null)));
    }
    if let Some(method) = msg.get("method").and_then(Value::as_str).map(str::to_owned) {
        let params = msg.get_mut("params").map(Value::take).unwrap_or(Value::Null);
        return Message::Notify(json!({ "method": method, "params": params }));
    }
    Message::Ignore
}

/// `<dataDir>` from the spec. `VNVR_DATA_DIR` overrides it for development.
pub fn data_dir() -> Option<PathBuf> {
    if let Some(dir) = std::env::var_os("VNVR_DATA_DIR") {
        return Some(PathBuf::from(dir));
    }
    #[cfg(windows)]
    {
        std::env::var_os("LOCALAPPDATA").map(|p| PathBuf::from(p).join("VNVR"))
    }
    #[cfg(target_os = "macos")]
    {
        std::env::var_os("HOME").map(|h| PathBuf::from(h).join("Library/Application Support/VNVR"))
    }
    #[cfg(all(unix, not(target_os = "macos")))]
    {
        std::env::var_os("XDG_DATA_HOME")
            .map(PathBuf::from)
            .or_else(|| std::env::var_os("HOME").map(|h| PathBuf::from(h).join(".local/share")))
            .map(|p| p.join("vnvr"))
    }
}

fn read_token(dir: &Path) -> Option<String> {
    let token = std::fs::read_to_string(dir.join("core.token")).ok()?;
    let token = token.trim();
    (!token.is_empty()).then(|| token.to_owned())
}

#[cfg(unix)]
async fn open(dir: &Path) -> std::io::Result<(Reader, Writer)> {
    let stream = tokio::net::UnixStream::connect(dir.join("core.sock")).await?;
    let (r, w) = stream.into_split();
    Ok((Box::new(r), Box::new(w)))
}

#[cfg(windows)]
async fn open(_dir: &Path) -> std::io::Result<(Reader, Writer)> {
    use tokio::net::windows::named_pipe::ClientOptions;
    let client = ClientOptions::new().open(r"\\.\pipe\vnvr-core")?;
    let (r, w) = tokio::io::split(client);
    Ok((Box::new(r), Box::new(w)))
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn device_calls_wait_longer() {
        assert_eq!(call_timeout("devices.add"), DEVICE_CALL_TIMEOUT);
        assert_eq!(call_timeout("live.open"), DEVICE_CALL_TIMEOUT);
        assert_eq!(call_timeout("devices.list"), CALL_TIMEOUT);
    }

    #[test]
    fn parses_result_error_and_notification() {
        match parse_message(json!({"jsonrpc":"2.0","id":7,"result":{"devices":[]}})) {
            Message::Reply(7, Ok(v)) => assert_eq!(v, json!({"devices":[]})),
            m => panic!("unexpected {m:?}"),
        }
        match parse_message(json!({"jsonrpc":"2.0","id":8,"error":{"code":1101,"message":"Wrong password."}})) {
            Message::Reply(8, Err(e)) => {
                assert_eq!(e.code, 1101);
                assert_eq!(e.message, "Wrong password.");
            }
            m => panic!("unexpected {m:?}"),
        }
        match parse_message(json!({"jsonrpc":"2.0","method":"stream.state","params":{"trackId":"t1","state":"reconnecting"}})) {
            Message::Notify(v) => assert_eq!(v["params"]["state"], "reconnecting"),
            m => panic!("unexpected {m:?}"),
        }
        assert!(matches!(parse_message(json!({"jsonrpc":"2.0"})), Message::Ignore));
    }

    #[cfg(unix)]
    #[test]
    fn finds_core_beside_the_app_only() {
        let dir = std::env::temp_dir().join(format!("vnvr-bundled-{}", std::process::id()));
        std::fs::create_dir_all(&dir).unwrap();
        let app = dir.join("vnvr-desktop");
        assert_eq!(bundled_core(&app), None);
        std::fs::write(dir.join("vnvr-core"), b"").unwrap();
        assert_eq!(bundled_core(&app), Some(dir.join("vnvr-core")));
        std::fs::remove_dir_all(&dir).unwrap();
    }
}
