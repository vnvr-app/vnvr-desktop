//! Papers as PDF without leaving the app (macOS). The paper is laid out in a web
//! view of its own, kept out of sight, and the system's print machinery writes
//! the pages: to a file the person chooses, to the share menu, or to a printer.

use crate::papers;
use objc2::rc::Retained;
use objc2::runtime::AnyObject;
use objc2::{AnyThread, MainThreadMarker, MainThreadOnly};
use objc2_app_kit::{NSPrintInfo, NSPrintJobSavingURL, NSPrintSaveJob, NSPrintingPaginationMode, NSSharingServicePicker, NSView, NSWindow};
use objc2_foundation::{NSArray, NSPoint, NSRect, NSRectEdge, NSSize, NSString, NSURL};
use objc2_web_kit::{WKWebView, WKWebViewConfiguration};
use std::cell::RefCell;
use std::path::PathBuf;
use std::time::Duration;
use tauri::{AppHandle, Manager, WebviewWindow};
use tauri_plugin_dialog::DialogExt;

/// A4 in points, and the white edge around the text.
const PAGE: (f64, f64) = (595.0, 842.0);
const MARGIN: f64 = 34.0;

thread_local! {
    /// The sheet being laid out. One at a time, on the main thread only.
    static SHEET: RefCell<Option<Retained<WKWebView>>> = const { RefCell::new(None) };
}

static ONE: tokio::sync::Mutex<()> = tokio::sync::Mutex::const_new(());

/// `action` is "save" (asks where), "share" or "print". Returns the saved path,
/// or None when nothing was saved (shared, printed, or the dialog was closed).
#[tauri::command]
pub async fn paper_pdf(app: AppHandle, name: String, html: String, action: String) -> Result<Option<String>, String> {
    if html.len() > papers::MAX_BYTES {
        return Err("too large".into());
    }
    let window = app.get_webview_window("main").ok_or("no window")?;
    let file = format!("{}.pdf", papers::file_stem(&name));
    let target = match action.as_str() {
        "save" => match choose(&app, &window, &file).await {
            Some(path) => Some(path),
            None => return Ok(None),
        },
        "share" => Some(papers::scratch_dir(&app)?.join(&file)),
        "print" => None,
        _ => return Err("unknown action".into()),
    };

    let _one = ONE.lock().await;
    let sealed = format!("{}{html}", papers::SEAL);
    on_main(&window, move |_| load(&sealed)).await??;
    wait_until_loaded(&window).await?;
    if let Some(path) = &target {
        // The save dialog already asked before replacing.
        let _ = std::fs::remove_file(path);
    }
    let to = target.clone();
    on_main(&window, move |w| print(w, to)).await??;
    let Some(path) = target else {
        // The print panel is open on the window; the sheet stays until the next paper.
        return Ok(None);
    };
    wait_until_written(&path).await?;
    on_main(&window, |_| clear()).await?;
    if action == "share" {
        let shared = path.clone();
        on_main(&window, move |w| share(w, &shared)).await??;
        return Ok(None);
    }
    Ok(Some(path.display().to_string()))
}

async fn choose(app: &AppHandle, window: &WebviewWindow, file: &str) -> Option<PathBuf> {
    let (tx, rx) = tokio::sync::oneshot::channel();
    app.dialog().file().set_parent(window).set_file_name(file).add_filter("PDF", &["pdf"]).save_file(move |f| {
        let _ = tx.send(f.and_then(|p| p.into_path().ok()));
    });
    rx.await.ok().flatten()
}

/// Runs `f` on the main thread with the app's window, and returns what it gives.
async fn on_main<T: Send + 'static>(window: &WebviewWindow, f: impl FnOnce(&NSWindow) -> T + Send + 'static) -> Result<T, String> {
    let (tx, rx) = tokio::sync::oneshot::channel();
    let w = window.clone();
    window
        .run_on_main_thread(move || {
            if let Ok(ptr) = w.ns_window() {
                // SAFETY: the pointer is the live NSWindow of this Tauri window.
                let ns = unsafe { &*ptr.cast::<NSWindow>() };
                let _ = tx.send(f(ns));
            }
        })
        .map_err(|e| e.to_string())?;
    rx.await.map_err(|_| "window closed".into())
}

fn text_width() -> f64 {
    PAGE.0 - 2.0 * MARGIN
}

fn load(html: &str) -> Result<(), String> {
    let mtm = MainThreadMarker::new().ok_or("not the main thread")?;
    let frame = NSRect::new(NSPoint::new(-10_000.0, 0.0), NSSize::new(text_width(), PAGE.1 - 2.0 * MARGIN));
    // SAFETY: plain WebKit calls on the main thread with valid objects.
    unsafe {
        let config = WKWebViewConfiguration::new(mtm);
        config.defaultWebpagePreferences().setAllowsContentJavaScript(false);
        let view = WKWebView::initWithFrame_configuration(WKWebView::alloc(mtm), frame, &config);
        view.loadHTMLString_baseURL(&NSString::from_str(html), None);
        clear();
        SHEET.with(|s| *s.borrow_mut() = Some(view));
    }
    Ok(())
}

fn clear() {
    SHEET.with(|s| {
        if let Some(view) = s.borrow_mut().take() {
            view.removeFromSuperview();
        }
    });
}

async fn wait_until_loaded(window: &WebviewWindow) -> Result<(), String> {
    for _ in 0..100 {
        tokio::time::sleep(Duration::from_millis(100)).await;
        // SAFETY: read on the main thread, where the view lives.
        let loading = on_main(window, |_| SHEET.with(|s| s.borrow().as_ref().is_some_and(|v| unsafe { v.isLoading() }))).await?;
        if !loading {
            // One more turn of the loop for the pictures to be drawn.
            tokio::time::sleep(Duration::from_millis(300)).await;
            return Ok(());
        }
    }
    Err("the paper did not load".into())
}

/// Sends the sheet to `file`, or to the print panel when there is none.
fn print(window: &NSWindow, file: Option<PathBuf>) -> Result<(), String> {
    let view = SHEET.with(|s| s.borrow().clone()).ok_or("nothing to print")?;
    let content = window.contentView().ok_or("no window")?;
    // A web view prints blank unless it belongs to a window.
    content.addSubview(&view);

    // A fresh one, so a chosen paper size or file never changes the shared settings.
    let info = NSPrintInfo::new();
    info.setPaperSize(NSSize::new(PAGE.0, PAGE.1));
    info.setTopMargin(MARGIN);
    info.setBottomMargin(MARGIN);
    info.setLeftMargin(MARGIN);
    info.setRightMargin(MARGIN);
    info.setHorizontalPagination(NSPrintingPaginationMode::Fit);
    info.setVerticalPagination(NSPrintingPaginationMode::Automatic);
    info.setVerticallyCentered(false);
    if let Some(path) = &file {
        let url = NSURL::fileURLWithPath(&NSString::from_str(&path.to_string_lossy()));
        // SAFETY: the key takes an NSURL.
        unsafe {
            info.setJobDisposition(NSPrintSaveJob);
            let value: &AnyObject = &url;
            info.dictionary().insert(NSPrintJobSavingURL, value);
        }
    }
    // SAFETY: WebKit's own print operation, run as a sheet of the window it is in.
    unsafe {
        let job = view.printOperationWithPrintInfo(&info);
        job.setShowsPrintPanel(file.is_none());
        job.setShowsProgressPanel(false);
        if let Some(printed) = job.view() {
            printed.setFrame(view.bounds());
        }
        job.runOperationModalForWindow_delegate_didRunSelector_contextInfo(window, None, None, std::ptr::null_mut());
    }
    Ok(())
}

/// The print job runs on its own; a PDF is whole once it ends with its marker.
async fn wait_until_written(path: &std::path::Path) -> Result<(), String> {
    for _ in 0..150 {
        tokio::time::sleep(Duration::from_millis(100)).await;
        if std::fs::read(path).is_ok_and(|b| is_whole_pdf(&b)) {
            return Ok(());
        }
    }
    Err("the PDF was not written".into())
}

fn is_whole_pdf(bytes: &[u8]) -> bool {
    bytes.starts_with(b"%PDF-") && bytes[bytes.len().saturating_sub(32)..].windows(5).any(|w| w == b"%%EOF")
}

/// The system's share menu (AirDrop, Mail, Messages and installed apps).
fn share(window: &NSWindow, path: &std::path::Path) -> Result<(), String> {
    let content: Retained<NSView> = window.contentView().ok_or("no window")?;
    let url = NSURL::fileURLWithPath(&NSString::from_str(&path.to_string_lossy()));
    let item: Retained<AnyObject> = url.into();
    let items = NSArray::from_retained_slice(&[item]);
    // SAFETY: the items are file URLs, which the picker accepts.
    let picker = unsafe { NSSharingServicePicker::initWithItems(NSSharingServicePicker::alloc(), &items) };
    let size = content.bounds().size;
    let anchor = NSRect::new(NSPoint::new(size.width / 2.0, size.height / 2.0), NSSize::new(1.0, 1.0));
    picker.showRelativeToRect_ofView_preferredEdge(anchor, &content, NSRectEdge::MinY);
    Ok(())
}

#[cfg(test)]
mod tests {
    use super::is_whole_pdf;

    #[test]
    fn a_half_written_file_is_not_a_pdf() {
        assert!(is_whole_pdf(b"%PDF-1.3\nbody\n%%EOF\n"));
        assert!(!is_whole_pdf(b"%PDF-1.3\nbody"));
        assert!(!is_whole_pdf(b""));
    }
}
