//! The picture in the clipboard, read by the shell. The web view asks the person
//! to confirm with a second "Paste" button before a page may read it.

/// A copied picture file larger than this is not read.
const MAX_FILE: u64 = 20 * 1024 * 1024;

/// The bytes of a picture file that was copied in the file manager.
#[cfg(any(target_os = "macos", windows))]
fn picture_file(path: &std::path::Path) -> Option<Vec<u8>> {
    let ext = path.extension()?.to_str()?.to_ascii_lowercase();
    let picture = ["png", "jpg", "jpeg", "heic", "tif", "tiff", "webp", "gif", "bmp"].contains(&ext.as_str());
    let meta = std::fs::metadata(path).ok()?;
    if !picture || !meta.is_file() || meta.len() > MAX_FILE {
        return None;
    }
    std::fs::read(path).ok()
}

/// PNG, TIFF or picture file bytes; empty when the clipboard holds no picture.
#[tauri::command]
pub fn clipboard_picture() -> tauri::ipc::Response {
    tauri::ipc::Response::new(read().unwrap_or_default())
}

#[cfg(target_os = "macos")]
fn read() -> Option<Vec<u8>> {
    use objc2_app_kit::{NSPasteboard, NSPasteboardTypeFileURL, NSPasteboardTypePNG, NSPasteboardTypeTIFF};
    let board = NSPasteboard::generalPasteboard();
    // A copied file also carries its icon as a picture, so the file comes first.
    // SAFETY: the type name is a constant of AppKit.
    if let Some(url) = board.stringForType(unsafe { NSPasteboardTypeFileURL }) {
        let path = objc2_foundation::NSURL::URLWithString(&url).and_then(|u| u.path())?;
        return picture_file(std::path::Path::new(&path.to_string()));
    }
    // SAFETY: the two type names are constants of AppKit.
    let kinds = unsafe { [NSPasteboardTypePNG, NSPasteboardTypeTIFF] };
    kinds
        .into_iter()
        .find_map(|kind| board.dataForType(kind))
        .map(|data| data.to_vec())
}

#[cfg(windows)]
fn read() -> Option<Vec<u8>> {
    use std::os::windows::process::CommandExt;
    const NO_WINDOW: u32 = 0x0800_0000;
    const SCRIPT: &str = "Add-Type -AssemblyName System.Windows.Forms,System.Drawing; \
        $i = [System.Windows.Forms.Clipboard]::GetImage(); if ($i) { \
        $m = New-Object System.IO.MemoryStream; $i.Save($m, [System.Drawing.Imaging.ImageFormat]::Png); \
        $b = $m.ToArray(); [Console]::OpenStandardOutput().Write($b, 0, $b.Length) }";
    // A copied file is not an image to Windows: its path is read apart.
    const FILE: &str = "Add-Type -AssemblyName System.Windows.Forms; \
        [Console]::OutputEncoding = [System.Text.Encoding]::UTF8; \
        $f = [System.Windows.Forms.Clipboard]::GetFileDropList(); if ($f.Count) { [Console]::Write($f[0]) }";
    let out = std::process::Command::new("powershell.exe")
        .args(["-NoProfile", "-NonInteractive", "-STA", "-Command", FILE])
        .creation_flags(NO_WINDOW)
        .output()
        .ok()?;
    let path = String::from_utf8(out.stdout).ok()?;
    if !path.is_empty() {
        return picture_file(std::path::Path::new(&path));
    }
    let out = std::process::Command::new("powershell.exe")
        .args(["-NoProfile", "-NonInteractive", "-STA", "-Command", SCRIPT])
        .creation_flags(NO_WINDOW)
        .output()
        .ok()?;
    out.status.success().then_some(out.stdout)
}

#[cfg(not(any(target_os = "macos", windows)))]
fn read() -> Option<Vec<u8>> {
    None
}
