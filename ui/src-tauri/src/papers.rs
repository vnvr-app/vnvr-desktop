//! The installer's quotes and records on paper. The macOS webview cannot print
//! a document of its own, so the paper is put in the app's own cache folder and
//! opened in the browser, which prints it or saves a PDF. It names the customer,
//! so the copy is removed after a day.

use std::io::Write;
use std::path::{Path, PathBuf};
use std::time::{Duration, SystemTime};
use tauri::{AppHandle, Manager};

/// How long a copy stays for the browser to read it again.
const KEEP: Duration = Duration::from_secs(24 * 60 * 60);

/// A paper with a floor plan and two signatures is far below this.
pub(crate) const MAX_BYTES: usize = 4 << 20;

/// Put in front of every paper here, not only by the page that sends it: the
/// file opens in the browser, so nothing in it may run or load.
pub(crate) const SEAL: &str = "<!doctype html><meta http-equiv=\"Content-Security-Policy\" content=\"default-src 'none'; style-src 'unsafe-inline'\">";

#[tauri::command]
pub fn paper_open(app: tauri::AppHandle, name: String, html: String) -> Result<String, String> {
    if html.len() > MAX_BYTES {
        return Err("too large".into());
    }
    let dir = scratch_dir(&app)?;
    let path = write_new(&dir, &file_stem(&name), format!("{SEAL}{html}").as_bytes()).map_err(|e| e.to_string())?;
    #[cfg(target_os = "macos")]
    let r = std::process::Command::new("open").arg(&path).spawn();
    #[cfg(target_os = "windows")]
    let r = std::process::Command::new("rundll32").arg("url.dll,FileProtocolHandler").arg(&path).spawn();
    #[cfg(not(any(target_os = "macos", target_os = "windows")))]
    let r = std::process::Command::new("xdg-open").arg(&path).spawn();
    r.map_err(|e| e.to_string())?;
    Ok(path.display().to_string())
}

fn papers_dir(app: &AppHandle) -> Result<PathBuf, String> {
    Ok(app.path().app_cache_dir().map_err(|e| e.to_string())?.join("papers"))
}

/// The folder for copies that expire, readable by this user only.
pub(crate) fn scratch_dir(app: &AppHandle) -> Result<PathBuf, String> {
    let dir = papers_dir(app)?;
    std::fs::create_dir_all(&dir).map_err(|e| e.to_string())?;
    #[cfg(unix)]
    {
        use std::os::unix::fs::PermissionsExt;
        std::fs::set_permissions(&dir, std::fs::Permissions::from_mode(0o700)).map_err(|e| e.to_string())?;
    }
    sweep(&dir, SystemTime::now());
    Ok(dir)
}

/// Removes old copies at start and every hour after, as the app may stay open in
/// the tray for days.
pub fn sweep_in_background(app: AppHandle) {
    std::thread::spawn(move || loop {
        if let Ok(dir) = papers_dir(&app) {
            sweep(&dir, SystemTime::now());
        }
        std::thread::sleep(Duration::from_secs(60 * 60));
    });
}

/// Removes the papers written more than KEEP before now; nothing else.
fn sweep(dir: &Path, now: SystemTime) {
    let Ok(entries) = std::fs::read_dir(dir) else { return };
    for path in entries.flatten().map(|e| e.path()) {
        if path.extension().is_none_or(|x| x != "html" && x != "pdf") {
            continue;
        }
        let written = std::fs::metadata(&path).and_then(|m| m.modified());
        if written.is_ok_and(|at| now.duration_since(at).is_ok_and(|age| age > KEEP)) {
            let _ = std::fs::remove_file(path);
        }
    }
}

/// Letters, digits, spaces, "-" and "_" only: the name holds a customer's name,
/// which must not choose a folder or an extension.
pub(crate) fn file_stem(name: &str) -> String {
    let kept: String = name.chars().map(|c| if c.is_alphanumeric() || c == '-' || c == '_' { c } else { ' ' }).take(80).collect();
    let words = kept.split_whitespace().collect::<Vec<_>>().join(" ");
    if words.is_empty() {
        "VNVR".into()
    } else {
        words
    }
}

/// Never writes over a file: "name.html", then "name (2).html" and so on.
fn write_new(dir: &Path, stem: &str, bytes: &[u8]) -> std::io::Result<PathBuf> {
    for n in 1..1000 {
        let path = dir.join(if n == 1 { format!("{stem}.html") } else { format!("{stem} ({n}).html") });
        match std::fs::OpenOptions::new().write(true).create_new(true).open(&path) {
            Ok(mut f) => {
                f.write_all(bytes)?;
                return Ok(path);
            }
            Err(e) if e.kind() == std::io::ErrorKind::AlreadyExists => {}
            Err(e) => return Err(e),
        }
    }
    Err(std::io::ErrorKind::AlreadyExists.into())
}

#[cfg(test)]
mod tests {
    use super::{file_stem, sweep, write_new, KEEP};
    use std::time::{Duration, SystemTime};

    #[test]
    fn old_papers_go_and_other_files_stay() {
        let dir = std::env::temp_dir().join(format!("vnvr-sweep-{}", std::process::id()));
        std::fs::create_dir_all(&dir).unwrap();
        let paper = write_new(&dir, "q", b"one").unwrap();
        let other = dir.join("keep.txt");
        std::fs::write(&other, b"x").unwrap();
        sweep(&dir, SystemTime::now());
        assert!(paper.exists());
        sweep(&dir, SystemTime::now() + KEEP + Duration::from_secs(60));
        assert!(!paper.exists() && other.exists());
        std::fs::remove_dir_all(dir).unwrap();
    }

    #[test]
    fn name_cannot_leave_the_folder() {
        assert_eq!(file_stem("Báo giá ../../etc/passwd.sh"), "Báo giá etc passwd sh");
        assert_eq!(file_stem("///"), "VNVR");
    }

    #[test]
    fn keeps_earlier_papers() {
        let dir = std::env::temp_dir().join(format!("vnvr-papers-{}", std::process::id()));
        std::fs::create_dir_all(&dir).unwrap();
        let a = write_new(&dir, "q", b"one").unwrap();
        let b = write_new(&dir, "q", b"two").unwrap();
        assert_eq!(b.file_name().unwrap(), "q (2).html");
        assert_eq!(std::fs::read(a).unwrap(), b"one");
        std::fs::remove_dir_all(dir).unwrap();
    }
}
