//! A handover package with camera passwords is made only after the person says
//! so in a dialog of the system's own. A page that has been tampered with could
//! otherwise ask for a package sealed to itself and read every password in it.
//! The dialog's words are fixed here, and it shows the receiving device's code,
//! which the core checks against the link the package is sealed to.

use crate::core_link::RpcError;
use serde_json::{Map, Value};
use tauri::{AppHandle, Manager};
use tauri_plugin_dialog::{DialogExt, MessageDialogButtons, MessageDialogKind};

pub const BUILD: &str = "site.handover.build";
/// What the UI is told when the person says no.
const CANCELLED: &str = "The package was not made";
/// The parameters of the core's build, spelled exactly.
const KEYS: [&str; 7] = ["projectIds", "deviceIds", "receiveLink", "receiverFingerprint", "withPassword", "keepsPassword", "installer"];

/// Only the keys the core knows, spelled exactly. The core matches names without
/// regard to case, so "WithPassword" would otherwise pass the question by.
fn known(params: &Value) -> Value {
    let mut out = Map::new();
    for key in KEYS {
        if let Some(v) = params.get(key) {
            out.insert(key.into(), v.clone());
        }
    }
    Value::Object(out)
}

/// The question to put before this package is made, or None when it carries no
/// password.
fn question(params: &Value) -> Option<String> {
    if params.get("withPassword") != Some(&Value::Bool(true)) {
        return None;
    }
    let code: String = params
        .get("receiverFingerprint")
        .and_then(Value::as_str)
        .unwrap_or("")
        .chars()
        .filter(|c| c.is_ascii_digit() || *c == ' ')
        .take(40)
        .collect();
    let (vi, en) = match params.get("deviceIds").and_then(Value::as_array) {
        Some(list) => (format!("{} thiết bị", list.len()), format!("{} device(s)", list.len())),
        None => ("mọi thiết bị của công trình".into(), "every device of the projects".into()),
    };
    Some(format!(
        "Gói bàn giao sẽ chứa mật khẩu camera của {vi}.\n\
         Chỉ đồng ý nếu chính bạn đang bàn giao và mã dưới đây giống mã trên máy của khách.\n\n\
         The package will hold the camera passwords of {en}.\n\
         Agree only if you are handing over yourself and this code is the one on the customer's device.\n\n\
         {code}"
    ))
}

/// The parameters to send on, after asking where a password would leave.
pub async fn handover(app: &AppHandle, params: Value) -> Result<Value, RpcError> {
    let params = known(&params);
    let Some(text) = question(&params) else { return Ok(params) };
    let (tx, rx) = tokio::sync::oneshot::channel();
    let mut ask = app.dialog().message(text);
    // On the app's own window, so it cannot end up behind it.
    if let Some(window) = app.get_webview_window("main") {
        ask = ask.parent(&window);
    }
    ask
        .title("VNVR")
        .kind(MessageDialogKind::Warning)
        .buttons(MessageDialogButtons::OkCancelCustom("Đồng ý / Agree".into(), "Hủy / Cancel".into()))
        .show(move |ok| {
            let _ = tx.send(ok);
        });
    if rx.await.unwrap_or(false) {
        Ok(params)
    } else {
        Err(RpcError { code: -32602, message: CANCELLED.into(), data: None })
    }
}

#[cfg(test)]
mod tests {
    use super::{known, question};
    use serde_json::json;

    #[test]
    fn asks_only_when_passwords_leave() {
        let q = question(&json!({"withPassword": true, "deviceIds": ["a", "b"], "receiverFingerprint": "1234 5678 <b>"})).unwrap();
        assert!(q.contains("2 thiết bị") && q.ends_with("1234 5678 "));
        assert!(question(&json!({"withPassword": false})).is_none());
    }

    #[test]
    fn another_spelling_does_not_reach_the_core() {
        let p = known(&json!({"WithPassword": true, "withpa\u{17f}\u{17f}word": true, "receiveLink": "x"}));
        assert_eq!(p, json!({"receiveLink": "x"}));
    }
}
