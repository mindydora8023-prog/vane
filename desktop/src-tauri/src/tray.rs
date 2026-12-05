//! The notification-area icon and what its clicks do.
//!
//! A proxy client lives in the tray: the window is a thing you open to look at it,
//! and the tray icon is what stays. So:
//!
//!   * Left click (single or double) shows the main window. That is the whole point
//!     of the icon when the window is hidden.
//!   * The right-click menu has 打开主界面, the current takeover state, and 退出 Vane.
//!     The state line is greyed out; it is a readout, not a control.
//!
//! The state line is refreshed whenever the icon is clicked, by reading local.json
//! (the request the core honours). Reading the file, rather than querying the core,
//! keeps the tray working while the core is still starting or has just stopped.

use std::sync::Mutex;

use serde::Deserialize;
use tauri::{
    menu::{Menu, MenuItem},
    tray::{MouseButton, MouseButtonState, TrayIconBuilder, TrayIconEvent},
    AppHandle, Manager, WindowEvent, WebviewWindow,
};

/// TrayState holds the handle to the status menu item so its text can be refreshed.
pub struct TrayState {
    status_item: Mutex<Option<MenuItem<tauri::Wry>>>,
}

impl TrayState {
    pub fn new() -> Self {
        TrayState {
            status_item: Mutex::new(None),
        }
    }
}

/// build creates the tray icon and its menu.
pub fn build(app: &AppHandle) -> tauri::Result<()> {
    let open_item = MenuItem::with_id(app, "open", "打开主界面", true, None::<&str>)?;
    // Disabled: the status is shown, never chosen.
    let status_item = MenuItem::with_id(app, "status", takeover_label(), false, None::<&str>)?;
    let quit_item = MenuItem::with_id(app, "quit", "退出 Vane", true, None::<&str>)?;
    let menu = Menu::with_items(app, &[&open_item, &status_item, &quit_item])?;

    let mut builder = TrayIconBuilder::with_id("main")
        .tooltip("Vane")
        .menu(&menu)
        // The menu belongs to the right button; left click opens the window.
        .show_menu_on_left_click(false)
        .on_menu_event(|app, event| match event.id.as_ref() {
            "open" => show_main(app),
            "quit" => crate::request_quit(app),
            _ => {}
        })
        .on_tray_icon_event(|tray, event| {
            let app = tray.app_handle();
            match event {
                TrayIconEvent::Click {
                    button: MouseButton::Left,
                    button_state: MouseButtonState::Up,
                    ..
                } => {
                    refresh_status(app);
                    show_main(app);
                }
                TrayIconEvent::DoubleClick {
                    button: MouseButton::Left,
                    ..
                } => show_main(app),
                // Refresh before the menu paints, so the state line is current.
                TrayIconEvent::Click {
                    button: MouseButton::Right,
                    ..
                } => refresh_status(app),
                _ => {}
            }
        });

    if let Some(icon) = app.default_window_icon() {
        builder = builder.icon(icon.clone());
    }
    builder.build(app)?;

    if let Some(state) = app.try_state::<TrayState>() {
        if let Ok(mut slot) = state.status_item.lock() {
            *slot = Some(status_item);
        }
    }
    Ok(())
}

/// refresh_status re-reads local.json and updates the greyed status line.
fn refresh_status(app: &AppHandle) {
    let label = takeover_label();
    if let Some(state) = app.try_state::<TrayState>() {
        if let Ok(slot) = state.status_item.lock() {
            if let Some(item) = slot.as_ref() {
                let _ = item.set_text(label);
            }
        }
    }
}

/// LocalTakeover is the slice of local.json the tray shows.
#[derive(Deserialize)]
struct LocalTakeover {
    #[serde(default, rename = "takeoverEnabled")]
    enabled: bool,
    #[serde(default, rename = "takeoverMethod")]
    method: String,
}

/// takeover_label is the "current takeover state" line.
///
/// The file is the device's request, which is what the tray can report without the
/// core. A missing or unreadable file reads as "未知" rather than guessing.
fn takeover_label() -> String {
    let path = crate::core_manager::data_dir().join("local.json");
    let parsed = std::fs::read_to_string(&path)
        .ok()
        .and_then(|body| serde_json::from_str::<LocalTakeover>(&body).ok());
    match parsed {
        Some(local) if !local.enabled => "接管状态：未接管".to_string(),
        Some(local) if local.method == "tun" => "接管状态：TUN 运行中".to_string(),
        Some(_) => "接管状态：系统代理运行中".to_string(),
        None => "接管状态：未知".to_string(),
    }
}

/// show_main shows and focuses the main window, restoring it if it was minimised.
pub fn show_main(app: &AppHandle) {
    if let Some(window) = app.get_webview_window("main") {
        let _ = window.unminimize();
        let _ = window.show();
        let _ = window.set_focus();
    }
}

/// hide_popover hides the popover window (the main window's close-to-tray path uses
/// the same idea). Kept for the tray window command.
pub fn hide_popover(app: &AppHandle) {
    if let Some(window) = app.get_webview_window("tray") {
        let _ = window.hide();
    }
}

/// watch_focus hides the popover whenever it loses focus.
pub fn watch_focus(window: &WebviewWindow) {
    let app = window.app_handle().clone();
    let label = window.label().to_string();
    window.on_window_event(move |event| {
        if let WindowEvent::Focused(false) = event {
            if label == "tray" {
                hide_popover(&app);
            }
        }
    });
}
