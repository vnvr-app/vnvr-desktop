//! Help menu: open the user guide or a new GitHub issue in the browser, and
//! report the OS for "Copy diagnostics". The webview passes a URL, but only
//! VNVR's own pages are opened; anything else is refused.

/// Places the Help menu may open. Keep in step with ui/src/lib/help.ts.
const ALLOWED: &[&str] = &[
    "https://github.com/vnvr-app/vnvr-desktop/",
    "https://vnvr.app/",
    // The VNVR Cloud sign-in page.
    "https://account.vnvr.app/login?",
    "https://api.vnvr.app/login?",
    // The sign-in pages of the drives VNVR can back up to.
    "https://accounts.google.com/o/oauth2/v2/auth?",
    "https://login.microsoftonline.com/common/oauth2/v2.0/authorize?",
    "https://www.dropbox.com/oauth2/authorize?",
];

/// True for an https URL on VNVR's own pages, with no spaces or control
/// characters (the query must already be percent-encoded).
pub fn allowed_url(url: &str) -> bool {
    url.len() <= 8192 && ALLOWED.iter().any(|p| url.starts_with(p)) && url.chars().all(|c| c.is_ascii_graphic())
}

#[tauri::command]
pub fn help_open(url: String) -> Result<(), String> {
    if !allowed_url(&url) {
        return Err("not a VNVR page".into());
    }
    #[cfg(target_os = "macos")]
    let r = std::process::Command::new("open").arg(&url).spawn();
    #[cfg(target_os = "windows")]
    let r = std::process::Command::new("rundll32").arg("url.dll,FileProtocolHandler").arg(&url).spawn();
    #[cfg(not(any(target_os = "macos", target_os = "windows")))]
    let r = std::process::Command::new("xdg-open").arg(&url).spawn();
    r.map(|_| ()).map_err(|e| e.to_string())
}

/// "macos aarch64", "windows x86_64": the OS family and CPU, nothing else.
#[tauri::command]
pub fn help_platform() -> String {
    format!("{} {}", std::env::consts::OS, std::env::consts::ARCH)
}

#[cfg(test)]
mod tests {
    use super::allowed_url;

    #[test]
    fn opens_only_vnvr_pages() {
        assert!(allowed_url("https://github.com/vnvr-app/vnvr-desktop/tree/main/docs/guide/vi"));
        assert!(allowed_url("https://github.com/vnvr-app/vnvr-desktop/issues/new?title=a&body=b%20c"));
        assert!(allowed_url("https://vnvr.app/guide"));
        assert!(allowed_url("https://accounts.google.com/o/oauth2/v2/auth?client_id=a"));
        assert!(!allowed_url("https://accounts.google.com/signin"));
        assert!(allowed_url("https://api.vnvr.app/login?id=abc_-1"));
        assert!(allowed_url("https://account.vnvr.app/login?id=abc_-1"));
        assert!(!allowed_url("https://api.vnvr.app/v1/installs"));
        assert!(!allowed_url("https://github.com/vnvr-app/other"));
        assert!(!allowed_url("https://vnvr.app.evil.example/"));
        assert!(!allowed_url("http://vnvr.app/"));
        assert!(!allowed_url("file:///etc/passwd"));
        assert!(!allowed_url("https://vnvr.app/ a"));
        assert!(!allowed_url("https://vnvr.app/\n"));
    }
}
