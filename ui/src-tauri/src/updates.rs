//! Self-update of the app and the core it ships (docs/release.md). The updater plugin reads a static manifest
//! (`latest.json`) from api.vnvr.app, or from the latest Release in
//! vnvr-app/vnvr-desktop when the API fails, downloads the package and
//! checks its minisign signature against the public key built into the app
//! before anything is installed.
//!
//! The core is part of the package, so it must stop before its files are
//! replaced and run the new binary afterwards:
//! - Windows: the plugin runs the NSIS installer and exits; the installer
//!   hooks stop the `vnvr-core` service (which stops go2rtc and vnvr-ai),
//!   replace the files, register and start the service again, then the
//!   installer starts the app.
//! - macOS: the shell stops whichever core runs (its own child, the
//!   LaunchAgent's or one left running for recording), keeps a copy of the
//!   current app and database, swaps the bundle and restarts; the new app
//!   starts the new core.
//!
//! After an update the new app checks that the core answers `hello` with the
//! new version within 30 s. If it does not, the UI says so, and on macOS
//! offers to put the previous app and database back. The plugin itself has
//! no rollback: on Windows the previous installer is not kept, so the UI
//! points to the release page instead.

use std::path::{Path, PathBuf};
use std::sync::Mutex;
use std::time::{Duration, SystemTime, UNIX_EPOCH};

use serde::{Deserialize, Serialize};
use serde_json::{json, Value};
use tauri::{AppHandle, Emitter, Manager, State};
use tauri_plugin_updater::{Update, UpdaterExt};

use crate::core_link::{self, CoreLink};

/// Download progress: `{downloaded, total?}` in bytes.
pub const PROGRESS_EVENT: &str = "update://progress";
/// The result of the check after an update changed: an [`AfterUpdate`].
pub const AFTER_EVENT: &str = "update://after";

/// How long the new core may take to answer after an update.
const HEALTH_TIMEOUT: Duration = Duration::from_secs(30);
/// How long one update endpoint may take to answer a check before the next
/// one (GitHub after api.vnvr.app) is tried. Without it a blocked or stalled
/// connection would hang the check and the fallback would never run. Only the
/// check: the download of a found update has no time limit.
const CHECK_TIMEOUT: Duration = Duration::from_secs(15);

// English sentences the UI passes to `t()`.
const MSG_NO_DATA_DIR: &str = "Cannot find the VNVR data folder.";
const MSG_NO_UPDATE: &str = "Check for updates first.";
const MSG_CORE_DOWN: &str = "The VNVR service did not start after the update.";
const MSG_CORE_OLD: &str = "The VNVR service is still running the previous version.";
const MSG_NOT_INSTALLED: &str = "The update was not installed.";
const MSG_NO_BACKUP: &str = "There is no previous version to go back to.";
#[cfg(not(target_os = "macos"))]
const MSG_ROLLBACK_UNSUPPORTED: &str = "Going back is only possible on macOS. Install the previous version from the release page.";

/// What the UI shows about an update found by [`update_check`].
#[derive(Debug, Clone, Serialize)]
#[serde(rename_all = "camelCase")]
pub struct UpdateInfo {
    pub version: String,
    pub current_version: String,
    pub notes: Option<String>,
    pub date: Option<String>,
    /// The user went back from this version once: automatic checks skip it.
    pub skipped: bool,
    /// Set when this version may no longer be used: the reason, per language.
    #[serde(skip_serializing_if = "Option::is_none")]
    pub required: Option<Value>,
}

/// The state of the check the app runs after an update.
#[derive(Debug, Clone, Default, Serialize, PartialEq)]
#[serde(rename_all = "camelCase")]
pub struct AfterUpdate {
    /// `none`, `checking`, `ok`, `failed`, `notInstalled` or `rolledBack`.
    pub state: String,
    pub from: String,
    pub to: String,
    pub core_version: Option<String>,
    pub reason: Option<String>,
    /// Version of the copy kept before the last update (macOS), if any.
    pub previous: Option<String>,
}

/// Written before installing; read by the new app at start-up.
#[derive(Debug, Clone, Serialize, Deserialize, PartialEq)]
pub struct Marker {
    pub from: String,
    pub to: String,
    pub at: u64,
}

#[derive(Default)]
pub struct Updates {
    pending: tokio::sync::Mutex<Option<Update>>,
    after: Mutex<AfterUpdate>,
}

fn now() -> u64 {
    SystemTime::now().duration_since(UNIX_EPOCH).map(|d| d.as_secs()).unwrap_or(0)
}

/// `<dataDir>/updates`: the marker, the skipped version and the macOS copy of
/// the previous version.
pub fn updates_dir(data: &Path) -> PathBuf {
    data.join("updates")
}
fn marker_path(data: &Path) -> PathBuf {
    updates_dir(data).join("pending.json")
}
fn rolled_back_path(data: &Path) -> PathBuf {
    updates_dir(data).join("rolled-back.json")
}
fn announced_path(data: &Path) -> PathBuf {
    updates_dir(data).join("announced")
}
fn skip_path(data: &Path) -> PathBuf {
    updates_dir(data).join("skip-version")
}
pub fn previous_dir(data: &Path) -> PathBuf {
    updates_dir(data).join("previous")
}

pub fn write_marker(data: &Path, m: &Marker) -> std::io::Result<()> {
    std::fs::create_dir_all(updates_dir(data))?;
    std::fs::write(marker_path(data), serde_json::to_vec(m)?)
}

pub fn read_marker(path: &Path) -> Option<Marker> {
    serde_json::from_slice(&std::fs::read(path).ok()?).ok()
}

fn skipped_version(data: &Path) -> Option<String> {
    let v = std::fs::read_to_string(skip_path(data)).ok()?;
    let v = v.trim();
    (!v.is_empty()).then(|| v.to_owned())
}

/// The version of the copy kept before the last update, when one is complete.
pub fn previous_version(data: &Path) -> Option<String> {
    let dir = previous_dir(data);
    let v = std::fs::read_to_string(dir.join("version")).ok()?;
    let v = v.trim();
    (!v.is_empty() && dir.join("VNVR.app").is_dir()).then(|| v.to_owned())
}

/// What the start-up check concludes from the marker, the running app's
/// version and the version the core reported (None: it did not answer).
pub fn judge(marker: &Marker, app_version: &str, core_version: Option<&str>) -> (&'static str, Option<&'static str>) {
    if app_version != marker.to {
        return ("notInstalled", Some(MSG_NOT_INSTALLED));
    }
    match core_version {
        None => ("failed", Some(MSG_CORE_DOWN)),
        Some(v) if v != marker.to => ("failed", Some(MSG_CORE_OLD)),
        Some(_) => ("ok", None),
    }
}

impl Updates {
    fn set_after(&self, app: &AppHandle, a: AfterUpdate) {
        *self.after.lock().unwrap() = a.clone();
        if let Some((kind, level, params)) = after_notice(&a) {
            let app = app.clone();
            tauri::async_runtime::spawn(async move { post(&app, kind, level, params).await });
        }
        let _ = app.emit(AFTER_EVENT, a);
    }

    /// At start-up: after an update (the marker exists), wait for the core and
    /// compare its version; after going back, say so.
    pub fn start(app: &AppHandle) {
        let Some(data) = core_link::data_dir() else { return };
        let app_version = app.package_info().version.to_string();
        let previous = previous_version(&data);
        let me = app.state::<Updates>();

        if let Some(m) = read_marker(&rolled_back_path(&data)) {
            let _ = std::fs::remove_file(rolled_back_path(&data));
            me.set_after(app, AfterUpdate { state: "rolledBack".into(), from: m.from, to: m.to, previous, ..Default::default() });
            return;
        }
        let Some(marker) = read_marker(&marker_path(&data)) else {
            me.set_after(app, AfterUpdate { state: "none".into(), previous, ..Default::default() });
            return;
        };
        me.set_after(
            app,
            AfterUpdate { state: "checking".into(), from: marker.from.clone(), to: marker.to.clone(), previous: previous.clone(), ..Default::default() },
        );

        let app = app.clone();
        tauri::async_runtime::spawn(async move {
            let core_version = wait_for_core(&app, &marker.to).await;
            let (state, reason) = judge(&marker, &app_version, core_version.as_deref());
            let _ = std::fs::remove_file(marker_path(&data));
            let mut previous = previous;
            if state == "ok" {
                // The new version works: the copy of the old one is no longer needed.
                let _ = std::fs::remove_dir_all(previous_dir(&data));
                previous = None;
            }
            app.state::<Updates>().set_after(
                &app,
                AfterUpdate {
                    state: state.into(),
                    from: marker.from,
                    to: marker.to,
                    core_version,
                    reason: reason.map(str::to_owned),
                    previous,
                },
            );
        });
    }
}

/// Puts a notice in the notification center of the core
/// (`notifications.add`). Best effort: an older core without it is ignored.
async fn post(app: &AppHandle, kind: &str, level: &str, params: Value) {
    let link = app.state::<CoreLink>();
    let p = json!({ "kind": kind, "level": level, "params": params, "link": "settings/about", "key": kind });
    if let Err(e) = link.call("notifications.add", p).await {
        eprintln!("vnvr: cannot add the {kind} notice: {}", e.message);
    }
}

/// The notice for what the start-up check found, if any: (kind, level, params).
pub fn after_notice(a: &AfterUpdate) -> Option<(&'static str, &'static str, Value)> {
    match a.state.as_str() {
        "ok" => Some(("update.installed", "ok", json!({ "version": a.to, "from": a.from }))),
        "failed" | "notInstalled" => Some((
            "update.failed",
            "error",
            json!({ "from": a.from, "to": a.to, "reason": a.reason.clone().unwrap_or_default() }),
        )),
        "rolledBack" => Some(("update.rolledBack", "warn", json!({ "version": a.to, "from": a.from }))),
        _ => None,
    }
}

/// Calls `hello` until the core answers with `want` or 30 s pass. Returns the
/// last version it reported, if it answered at all.
async fn wait_for_core(app: &AppHandle, want: &str) -> Option<String> {
    let deadline = tokio::time::Instant::now() + HEALTH_TIMEOUT;
    let mut seen = None;
    loop {
        let link = app.state::<CoreLink>();
        if let Ok(hello) = link.call("hello", json!({})).await {
            let v = hello.get("coreVersion").and_then(Value::as_str).unwrap_or_default().to_owned();
            if v == want {
                return Some(v);
            }
            seen = Some(v);
            // An old core still answering: drop the connection and ask again.
            link.reconnect().await;
        }
        if tokio::time::Instant::now() >= deadline {
            return seen;
        }
        tokio::time::sleep(Duration::from_secs(1)).await;
    }
}

fn info(u: &Update, skipped: bool) -> UpdateInfo {
    UpdateInfo {
        version: u.version.clone(),
        current_version: u.current_version.clone(),
        notes: u.body.clone().filter(|b| !b.trim().is_empty()),
        date: u.raw_json.get("pub_date").and_then(Value::as_str).map(str::to_owned),
        skipped,
        required: u.raw_json.get("required").map(|r| r.get("note").cloned().unwrap_or_else(|| json!({}))),
    }
}

/// Asks the update endpoint whether a newer version exists.
#[tauri::command]
pub async fn update_check(app: AppHandle, updates: State<'_, Updates>) -> Result<Option<UpdateInfo>, String> {
    let update = app
        .updater_builder()
        .timeout(CHECK_TIMEOUT)
        .build()
        .map_err(|e| e.to_string())?
        .check()
        .await
        .map_err(|e| e.to_string())?
        .map(|mut u| {
            // The package can take minutes to download.
            u.timeout = None;
            u
        });
    let skip = core_link::data_dir().and_then(|d| skipped_version(&d));
    let found = update.as_ref().map(|u| info(u, skip.as_deref() == Some(u.version.as_str())));
    *updates.pending.lock().await = update;
    // One notice per new version, not one per check.
    if let (Some(f), Some(data)) = (&found, core_link::data_dir()) {
        let seen = std::fs::read_to_string(announced_path(&data)).unwrap_or_default();
        if (!f.skipped || f.required.is_some()) && seen.trim() != f.version {
            let _ = std::fs::create_dir_all(updates_dir(&data));
            let _ = std::fs::write(announced_path(&data), &f.version);
            post(&app, "update.available", "info", json!({ "version": f.version, "current": f.current_version })).await;
        }
    }
    Ok(found)
}

/// What the start-up check found (also sent as `update://after`).
#[tauri::command]
pub fn update_after(updates: State<'_, Updates>) -> AfterUpdate {
    updates.after.lock().unwrap().clone()
}

/// Downloads the update found by [`update_check`], checks its signature, stops
/// the core and installs. On macOS the app then restarts; on Windows the
/// installer takes over and the app exits.
#[tauri::command]
pub async fn update_install(app: AppHandle, updates: State<'_, Updates>) -> Result<(), String> {
    let update = updates.pending.lock().await.clone().ok_or(MSG_NO_UPDATE)?;
    let data = core_link::data_dir().ok_or(MSG_NO_DATA_DIR)?;

    let mut downloaded: u64 = 0;
    let progress = app.clone();
    // download() checks the signature before it returns the bytes.
    let bytes = update
        .download(
            move |chunk, total| {
                downloaded += chunk as u64;
                let _ = progress.emit(PROGRESS_EVENT, json!({ "downloaded": downloaded, "total": total }));
            },
            || {},
        )
        .await
        .map_err(|e| e.to_string())?;

    let marker = Marker { from: update.current_version.clone(), to: update.version.clone(), at: now() };
    write_marker(&data, &marker).map_err(|e| e.to_string())?;

    let link = app.state::<CoreLink>();
    #[cfg(target_os = "macos")]
    {
        // Recording pauses from here until the new core runs.
        if let Err(e) = link.stop_for_update().await {
            link.resume();
            let _ = std::fs::remove_file(marker_path(&data));
            return Err(e);
        }
        let bundle = current_bundle();
        let installed = {
            let data = data.clone();
            let from = marker.from.clone();
            let update = update.clone();
            tauri::async_runtime::spawn_blocking(move || {
                if let Some(bundle) = &bundle {
                    // Best effort: without the copy the update still installs,
                    // only going back is not offered.
                    if let Err(e) = keep_previous(&data, bundle, &from) {
                        eprintln!("vnvr: cannot keep the previous version: {e}");
                    }
                }
                update.install(&bytes)
            })
            .await
            .map_err(|e| e.to_string())
            .and_then(|r| r.map_err(|e| e.to_string()))
        };
        if let Err(e) = installed {
            let _ = std::fs::remove_file(marker_path(&data));
            link.resume();
            // Start the core again (still the current version).
            let _ = link.call("hello", json!({})).await;
            return Err(e);
        }
        app.restart();
    }
    #[cfg(not(target_os = "macos"))]
    {
        // Windows: the installer hooks stop the service before they replace
        // files; install() starts the installer and exits this process.
        link.drop_connection().await;
        if let Err(e) = update.install(&bytes) {
            let _ = std::fs::remove_file(marker_path(&data));
            return Err(e.to_string());
        }
        app.restart();
    }
}

/// The page with every release, for installing a version by hand.
const RELEASES_URL: &str = "https://github.com/vnvr-app/vnvr-desktop/releases";

/// Opens the release page in the browser, or the folder with the core log.
/// Only these two fixed places: the webview never passes a path or a URL.
#[tauri::command]
pub fn update_open(target: String) -> Result<(), String> {
    let place = match target.as_str() {
        "releases" => RELEASES_URL.into(),
        "logs" => core_link::data_dir().ok_or(MSG_NO_DATA_DIR)?.join("logs").into_os_string(),
        _ => return Err("unknown target".into()),
    };
    #[cfg(target_os = "macos")]
    let r = std::process::Command::new("open").arg(&place).spawn();
    #[cfg(target_os = "windows")]
    let r = std::process::Command::new("explorer").arg(&place).spawn();
    #[cfg(not(any(target_os = "macos", target_os = "windows")))]
    let r = std::process::Command::new("xdg-open").arg(&place).spawn();
    r.map(|_| ()).map_err(|e| e.to_string())
}

/// Puts the previous app and database back (macOS) and restarts.
#[tauri::command]
pub async fn update_roll_back(app: AppHandle) -> Result<(), String> {
    #[cfg(target_os = "macos")]
    {
        let data = core_link::data_dir().ok_or(MSG_NO_DATA_DIR)?;
        let previous = previous_version(&data).ok_or(MSG_NO_BACKUP)?;
        let bundle = current_bundle().ok_or(MSG_NO_BACKUP)?;
        let current = app.package_info().version.to_string();
        let link = app.state::<CoreLink>();
        link.stop_for_update().await?;
        let restored = {
            let data = data.clone();
            tauri::async_runtime::spawn_blocking(move || restore_previous(&data, &bundle)).await.map_err(|e| e.to_string())?
        };
        if let Err(e) = restored {
            link.resume();
            let _ = link.call("hello", json!({})).await;
            return Err(e.to_string());
        }
        let _ = std::fs::write(skip_path(&data), &current);
        let _ = std::fs::write(rolled_back_path(&data), serde_json::to_vec(&Marker { from: current, to: previous, at: now() }).unwrap_or_default());
        let _ = std::fs::remove_file(marker_path(&data));
        app.restart();
    }
    #[cfg(not(target_os = "macos"))]
    {
        let _ = app;
        Err(MSG_ROLLBACK_UNSUPPORTED.into())
    }
}

/// `VNVR.app` around the running executable (`Contents/MacOS/<exe>`).
#[cfg(target_os = "macos")]
fn current_bundle() -> Option<PathBuf> {
    let exe = std::env::current_exe().ok()?;
    bundle_of(&exe)
}

pub fn bundle_of(exe: &Path) -> Option<PathBuf> {
    let bundle = exe.parent()?.parent()?.parent()?;
    (bundle.extension().is_some_and(|e| e == "app") && exe.parent()?.ends_with("Contents/MacOS")).then(|| bundle.to_path_buf())
}

/// The core database and its WAL files.
const DB_FILES: [&str; 3] = ["core.db", "core.db-wal", "core.db-shm"];

/// Copies the current app and the core database (the core is stopped) to
/// `<dataDir>/updates/previous`, replacing an older copy. A newer core
/// migrates the database, and an older core refuses a newer schema, so going
/// back needs both.
#[cfg(target_os = "macos")]
fn keep_previous(data: &Path, bundle: &Path, version: &str) -> std::io::Result<()> {
    let dir = previous_dir(data);
    let _ = std::fs::remove_dir_all(&dir);
    std::fs::create_dir_all(&dir)?;
    // ditto keeps the code signature, extended attributes and symlinks.
    let ok = std::process::Command::new("/usr/bin/ditto").arg(bundle).arg(dir.join("VNVR.app")).status()?.success();
    if !ok {
        let _ = std::fs::remove_dir_all(&dir);
        return Err(std::io::Error::other("ditto failed"));
    }
    for f in DB_FILES {
        let src = data.join(f);
        if src.is_file() {
            std::fs::copy(&src, dir.join(f))?;
        }
    }
    // Written last: the copy counts only once it is complete.
    std::fs::write(dir.join("version"), version)
}

/// Swaps the kept copy in for the current bundle and restores the database.
#[cfg(target_os = "macos")]
fn restore_previous(data: &Path, bundle: &Path) -> std::io::Result<()> {
    let dir = previous_dir(data);
    let kept = dir.join("VNVR.app");
    let parent = bundle.parent().ok_or_else(|| std::io::Error::other("no parent"))?;
    let aside = parent.join(format!(".VNVR-failed-{}.app", now()));
    std::fs::rename(bundle, &aside)?;
    let put_back = std::fs::rename(&kept, bundle).or_else(|_| {
        // Another volume: copy instead.
        let ok = std::process::Command::new("/usr/bin/ditto").arg(&kept).arg(bundle).status()?.success();
        if ok { Ok(()) } else { Err(std::io::Error::other("ditto failed")) }
    });
    if let Err(e) = put_back {
        let _ = std::fs::remove_dir_all(bundle);
        std::fs::rename(&aside, bundle)?;
        return Err(e);
    }
    let _ = std::fs::remove_dir_all(&aside);
    for f in DB_FILES {
        let _ = std::fs::remove_file(data.join(f));
        let src = dir.join(f);
        if src.is_file() {
            std::fs::copy(&src, data.join(f))?;
        }
    }
    std::fs::remove_dir_all(&dir)
}

#[cfg(test)]
mod tests {
    use super::*;

    fn m() -> Marker {
        Marker { from: "0.1.0".into(), to: "0.2.0".into(), at: 1 }
    }

    #[test]
    fn judges_the_core_after_an_update() {
        assert_eq!(judge(&m(), "0.2.0", Some("0.2.0")), ("ok", None));
        assert_eq!(judge(&m(), "0.2.0", None), ("failed", Some(MSG_CORE_DOWN)));
        assert_eq!(judge(&m(), "0.2.0", Some("0.1.0")), ("failed", Some(MSG_CORE_OLD)));
        // The installer was cancelled (Windows UAC) or failed.
        assert_eq!(judge(&m(), "0.1.0", Some("0.1.0")), ("notInstalled", Some(MSG_NOT_INSTALLED)));
    }

    #[test]
    fn marker_and_previous_copy_round_trip() {
        let data = std::env::temp_dir().join(format!("vnvr-updates-{}", std::process::id()));
        let _ = std::fs::remove_dir_all(&data);
        write_marker(&data, &m()).unwrap();
        assert_eq!(read_marker(&marker_path(&data)), Some(m()));
        assert_eq!(previous_version(&data), None);
        std::fs::create_dir_all(previous_dir(&data).join("VNVR.app")).unwrap();
        assert_eq!(previous_version(&data), None, "no version file yet: the copy is incomplete");
        std::fs::write(previous_dir(&data).join("version"), "0.1.0\n").unwrap();
        assert_eq!(previous_version(&data).as_deref(), Some("0.1.0"));
        std::fs::write(skip_path(&data), "0.2.0").unwrap();
        assert_eq!(skipped_version(&data).as_deref(), Some("0.2.0"));
        std::fs::remove_dir_all(&data).unwrap();
    }

    #[test]
    fn notices_for_each_outcome() {
        let a = |state: &str| AfterUpdate { state: state.into(), from: "0.1.0".into(), to: "0.2.0".into(), ..Default::default() };
        assert_eq!(after_notice(&a("ok")).map(|n| n.0), Some("update.installed"));
        assert_eq!(after_notice(&a("failed")).map(|n| n.1), Some("error"));
        assert_eq!(after_notice(&a("notInstalled")).map(|n| n.0), Some("update.failed"));
        assert_eq!(after_notice(&a("rolledBack")).map(|n| n.0), Some("update.rolledBack"));
        assert!(after_notice(&a("none")).is_none());
        assert!(after_notice(&a("checking")).is_none());
    }

    #[test]
    fn finds_the_app_bundle() {
        assert_eq!(bundle_of(Path::new("/Applications/VNVR.app/Contents/MacOS/vnvr-desktop")), Some(PathBuf::from("/Applications/VNVR.app")));
        assert_eq!(bundle_of(Path::new("/x/target/debug/vnvr-desktop")), None);
    }
}
