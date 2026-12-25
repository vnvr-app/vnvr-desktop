//! Thin desktop shell: window, tray and the bridge to vnvr-core. No camera
//! logic lives here; the webview calls `rpc` and listens to `core://notify`.

mod core_link;
mod clipboard;
mod confirm;
mod help;
mod papers;
#[cfg(target_os = "macos")]
mod pdf;
mod updates;

use core_link::{CoreLink, RpcError};
use serde_json::{json, Value};
use tauri::menu::{Menu, MenuItem};
use tauri::tray::TrayIconBuilder;
use tauri::{AppHandle, Manager, RunEvent, State, Wry};

#[tauri::command]
async fn rpc(app: AppHandle, link: State<'_, CoreLink>, method: String, params: Option<Value>) -> Result<Value, RpcError> {
    let params = match params {
        None | Some(Value::Null) => json!({}),
        Some(p) => p,
    };
    let params = if method == confirm::BUILD { confirm::handover(&app, params).await? } else { params };
    link.call(&method, params).await
}

/// A translation the user dropped into `<user data>/VNVR/locales/<code>.json`,
/// picked up without rebuilding the app.
#[tauri::command]
fn user_catalog(code: String) -> Option<String> {
    let valid = !code.is_empty() && code.len() <= 16 && code.chars().all(|c| c.is_ascii_alphanumeric() || c == '-' || c == '_');
    if !valid {
        return None;
    }
    std::fs::read_to_string(user_locales_dir()?.join(format!("{code}.json"))).ok()
}

fn user_locales_dir() -> Option<std::path::PathBuf> {
    #[cfg(windows)]
    let base = std::env::var_os("APPDATA").map(|p| std::path::PathBuf::from(p).join("VNVR"));
    #[cfg(not(windows))]
    let base = core_link::data_dir();
    base.map(|b| b.join("locales"))
}

struct TrayItems {
    show: MenuItem<Wry>,
    quit: MenuItem<Wry>,
}

/// The webview owns translations; it sends the tray labels after loading a language.
/// Shows a saved clip or picture in Finder / Explorer. Runs the system file
/// manager directly (no shell); it only selects the file, never opens it.
#[tauri::command]
fn reveal_path(path: String) -> Result<(), String> {
    let p = std::path::Path::new(&path);
    if !p.is_absolute() || !p.exists() {
        return Err("not found".into());
    }
    #[cfg(target_os = "macos")]
    let r = std::process::Command::new("open").arg("-R").arg(p).spawn();
    #[cfg(target_os = "windows")]
    let r = std::process::Command::new("explorer").arg(format!("/select,{}", p.display())).spawn();
    #[cfg(not(any(target_os = "macos", target_os = "windows")))]
    let r = std::process::Command::new("xdg-open").arg(p.parent().unwrap_or(p)).spawn();
    r.map(|_| ()).map_err(|e| e.to_string())
}

/// The AI video lab's "Choose a video": the system's
/// open dialog, filtered to the containers the core reads. Returns the path
/// picked, or None when the user closes the dialog. The core checks the path
/// again (absolute, a regular video file) before reading it.
#[tauri::command]
async fn pick_video(app: tauri::AppHandle, title: String) -> Option<String> {
    use tauri_plugin_dialog::DialogExt;
    let (tx, rx) = tokio::sync::oneshot::channel();
    app.dialog()
        .file()
        .set_title(title)
        .add_filter(
            "Video",
            &["mp4", "m4v", "mov", "mkv", "ts", "mts", "m2ts", "3gp", "h264", "264", "h265", "265", "hevc"],
        )
        .pick_file(move |f| {
            let _ = tx.send(f.and_then(|p| p.into_path().ok()).map(|p| p.display().to_string()));
        });
    rx.await.ok().flatten()
}

/// Backups: the folder backups go to. Returns the
/// folder picked, or None. The core checks it can write there.
#[tauri::command]
async fn pick_folder(app: tauri::AppHandle, title: String) -> Option<String> {
    use tauri_plugin_dialog::DialogExt;
    let (tx, rx) = tokio::sync::oneshot::channel();
    app.dialog().file().set_title(title).pick_folder(move |f| {
        let _ = tx.send(f.and_then(|p| p.into_path().ok()).map(|p| p.display().to_string()));
    });
    rx.await.ok().flatten()
}

/// Backups: a backup file to restore. The core opens it only with the
/// passphrase and checks it before anything changes.
#[tauri::command]
async fn pick_backup(app: tauri::AppHandle, title: String) -> Option<String> {
    use tauri_plugin_dialog::DialogExt;
    let (tx, rx) = tokio::sync::oneshot::channel();
    app.dialog()
        .file()
        .set_title(title)
        .add_filter("VNVR backup", &["vnvrbak"])
        .pick_file(move |f| {
            let _ = tx.send(f.and_then(|p| p.into_path().ok()).map(|p| p.display().to_string()));
        });
    rx.await.ok().flatten()
}

/// Sites the security check links to (core/internal/security/vulns.json).
/// Only these open, so the webview cannot use this to launch anything else.
const ADVISORY_HOSTS: &[&str] = &[
    "nvd.nist.gov",
    "www.cisa.gov",
    "www.hikvision.com",
    "jvn.jp",
    "us.dahuasecurity.com",
    "www.dahuasecurity.com",
];

/// Whether url is a plain https link to one of ADVISORY_HOSTS.
fn advisory_url_ok(url: &str) -> bool {
    let Some(rest) = url.strip_prefix("https://") else { return false };
    let host = rest.split(['/', '?', '#']).next().unwrap_or("");
    ADVISORY_HOSTS.contains(&host)
        && url.len() < 512
        && url.chars().all(|c| c.is_ascii_graphic() && !matches!(c, '"' | '\'' | '<' | '>' | '`' | '^' | '|' | '&'))
}

/// Opens a security advisory (vendor, NVD, CISA) in the default browser.
#[tauri::command]
fn open_advisory(url: String) -> Result<(), String> {
    if !advisory_url_ok(&url) {
        return Err("not an advisory link".into());
    }
    #[cfg(target_os = "macos")]
    let r = std::process::Command::new("open").arg(&url).spawn();
    #[cfg(target_os = "windows")]
    let r = std::process::Command::new("explorer").arg(&url).spawn();
    #[cfg(not(any(target_os = "macos", target_os = "windows")))]
    let r = std::process::Command::new("xdg-open").arg(&url).spawn();
    r.map(|_| ()).map_err(|e| e.to_string())
}

#[tauri::command]
fn set_tray_labels(items: State<'_, TrayItems>, show: String, quit: String) -> Result<(), String> {
    items.show.set_text(show).map_err(|e| e.to_string())?;
    items.quit.set_text(quit).map_err(|e| e.to_string())
}

fn show_main(app: &AppHandle) {
    if let Some(w) = app.get_webview_window("main") {
        let _ = w.unminimize();
        let _ = w.show();
        let _ = w.set_focus();
    }
}

#[cfg_attr(mobile, tauri::mobile_entry_point)]
pub fn run() {
    tauri::Builder::default()
        .plugin(tauri_plugin_updater::Builder::new().build())
        .plugin(tauri_plugin_dialog::init())
        .setup(|app| {
            app.manage(CoreLink::new(app.handle().clone()));
            app.manage(updates::Updates::default());
            // Printed papers hold customers' details; old copies are removed.
            papers::sweep_in_background(app.handle().clone());
            // After an update: check that the new core answers.
            updates::Updates::start(app.handle());
            // Connect (and on macOS start the bundled core) while the webview loads.
            // CoreLink serialises connects, so this and the update check share one.
            let handle = app.handle().clone();
            tauri::async_runtime::spawn(async move {
                let _ = handle.state::<CoreLink>().call("hello", json!({})).await;
            });

            let show = MenuItem::with_id(app, "show", "Show VNVR", true, None::<&str>)?;
            let quit = MenuItem::with_id(app, "quit", "Quit", true, None::<&str>)?;
            let menu = Menu::with_items(app, &[&show, &quit])?;
            app.manage(TrayItems { show, quit });

            let mut tray = TrayIconBuilder::with_id("main")
                .tooltip("VNVR")
                .menu(&menu)
                .show_menu_on_left_click(true)
                .on_menu_event(|app, event| match event.id().as_ref() {
                    "show" => show_main(app),
                    "quit" => app.exit(0),
                    _ => {}
                });
            // macOS menu bar: the monochrome glyph as a template image, so the
            // system tints it. Windows and Linux do not tint tray icons, so they
            // get the small full-lens mark on the brand tile, which reads on light
            // and dark taskbars. Sources: design/logo/vnvr-tray*.svg.
            #[cfg(target_os = "macos")]
            {
                tray = tray
                    .icon(tauri::image::Image::from_bytes(include_bytes!("../icons/tray.png"))?)
                    .icon_as_template(true);
            }
            // Windows draws the tray at 16-32 px: 32 px scales down cleanly.
            #[cfg(target_os = "windows")]
            {
                tray = tray.icon(tauri::image::Image::from_bytes(include_bytes!(
                    "../icons/tray-color.png"
                ))?);
            }
            // Linux panels vary (22-48 px): give them the larger render.
            #[cfg(not(any(target_os = "macos", target_os = "windows")))]
            {
                tray = tray.icon(tauri::image::Image::from_bytes(include_bytes!(
                    "../icons/tray-color-64.png"
                ))?);
            }
            tray.build(app)?;
            Ok(())
        })
        .invoke_handler(tauri::generate_handler![
            rpc,
            user_catalog,
            set_tray_labels,
            reveal_path,
            pick_video,
            clipboard::clipboard_picture,
            pick_folder,
            pick_backup,
            open_advisory,
            help::help_open,
            help::help_platform,
            papers::paper_open,
            #[cfg(target_os = "macos")]
            pdf::paper_pdf,
            updates::update_check,
            updates::update_install,
            updates::update_after,
            updates::update_roll_back,
            updates::update_open
        ])
        .build(tauri::generate_context!())
        .expect("error while building the VNVR shell")
        .run(|app, event| {
            if let RunEvent::Exit = event {
                app.state::<CoreLink>().shutdown();
            }
        });
}

#[cfg(test)]
mod tests {
    use super::advisory_url_ok;

    #[test]
    fn opens_only_advisory_links() {
        assert!(advisory_url_ok("https://nvd.nist.gov/vuln/detail/CVE-2021-36260"));
        assert!(advisory_url_ok("https://www.cisa.gov/news-events/ics-advisories/icsa-17-124-01"));
        assert!(!advisory_url_ok("http://nvd.nist.gov/vuln/detail/CVE-2021-36260"));
        assert!(!advisory_url_ok("https://nvd.nist.gov.example.com/x"));
        assert!(!advisory_url_ok("https://example.com/?u=https://nvd.nist.gov"));
        assert!(!advisory_url_ok("file:///etc/passwd"));
        assert!(!advisory_url_ok("https://nvd.nist.gov/a b"));
        assert!(!advisory_url_ok("https://nvd.nist.gov/a&calc"));
    }
}
