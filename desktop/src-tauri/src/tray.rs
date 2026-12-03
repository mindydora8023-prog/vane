//! The notification-area icon and its popover.
//!
//! Two things here are worth more than the rest:
//!
//!   1. The popover window is created at startup and hidden, never created on
//!      demand. A window created on click paints its background for the first time
//!      in front of the user, which is the white flash. Creating it early, with the
//!      same dark background as the app, means the first thing the user sees is the
//!      content.
//!
//!   2. The position is computed in physical pixels from the monitor's work area.
//!      At 2560x1600 with 150% scaling, mixing a logical 360x480 with a physical
//!      work area puts the popover in the wrong place or off the screen. The size is
//!      converted with the monitor's own scale factor, and the result is clamped
//!      into the work area so it can never hang off an edge or under the taskbar.

use std::sync::Mutex;
use std::time::{Duration, Instant};

use tauri::{
    menu::{Menu, MenuItem},
    tray::{MouseButton, MouseButtonState, TrayIconBuilder, TrayIconEvent},
    AppHandle, Manager, PhysicalPosition, Position, WindowEvent, WebviewWindow,
};

/// How long after the popover hides a tray click is ignored.
///
/// Clicking the icon while the popover is open first takes focus away (which hides
/// it) and then delivers the click. Without this window the click would immediately
/// reopen what the focus loss just closed, and the icon would appear not to toggle.
const REOPEN_GUARD: Duration = Duration::from_millis(200);

/// The margin kept between the popover and the work area, in physical pixels.
const EDGE_MARGIN: f64 = 8.0;

/// TrayState is the small amount of memory a tray needs.
pub struct TrayState {
    last_hidden: Mutex<Option<Instant>>,
}

impl TrayState {
    pub fn new() -> Self {
        TrayState {
            last_hidden: Mutex::new(None),
        }
    }

    fn remember_hidden(&self) {
        if let Ok(mut slot) = self.last_hidden.lock() {
            *slot = Some(Instant::now());
        }
    }

    fn recently_hidden(&self) -> bool {
        match self.last_hidden.lock() {
            Ok(slot) => match *slot {
                Some(at) => at.elapsed() < REOPEN_GUARD,
                None => false,
            },
            Err(_) => false,
        }
    }
}

/// build creates the tray icon and its menu.
pub fn build(app: &AppHandle) -> tauri::Result<()> {
    // The menu is the right-click fallback and the only way to quit without a
    // visible window. Left click opens the popover instead.
    let open_item = MenuItem::with_id(app, "open", "打开主窗口", true, None::<&str>)?;
    let quit_item = MenuItem::with_id(app, "quit", "退出 Vane", true, None::<&str>)?;
    let menu = Menu::with_items(app, &[&open_item, &quit_item])?;

    let mut builder = TrayIconBuilder::with_id("main")
        .tooltip("Vane")
        .menu(&menu)
        // The menu belongs to right click; left click toggles the popover.
        .show_menu_on_left_click(false)
        .on_menu_event(|app, event| match event.id.as_ref() {
            "open" => show_main(app),
            "quit" => crate::request_quit(app),
            _ => {}
        })
        .on_tray_icon_event(|tray, event| {
            if let TrayIconEvent::Click {
                button: MouseButton::Left,
                button_state: MouseButtonState::Up,
                rect,
                ..
            } = event
            {
                let app = tray.app_handle().clone();
                toggle_popover(&app, rect.position, rect.size);
            }
        });

    if let Some(icon) = app.default_window_icon() {
        builder = builder.icon(icon.clone());
    }
    builder.build(app)?;
    Ok(())
}

/// show_main shows and focuses the main window, restoring it if it was minimised.
pub fn show_main(app: &AppHandle) {
    if let Some(window) = app.get_webview_window("main") {
        let _ = window.unminimize();
        let _ = window.show();
        let _ = window.set_focus();
    }
}

/// hide_popover hides the popover and remembers when, for the reopen guard.
pub fn hide_popover(app: &AppHandle) {
    if let Some(window) = app.get_webview_window("tray") {
        let _ = window.hide();
    }
    if let Some(state) = app.try_state::<TrayState>() {
        state.remember_hidden();
    }
}

/// toggle_popover shows the popover at the icon, or hides it if it is already open.
fn toggle_popover(app: &AppHandle, icon_pos: Position, icon_size: tauri::Size) {
    let Some(window) = app.get_webview_window("tray") else {
        return;
    };

    // Already visible means this click is the "close" half of a toggle.
    if window.is_visible().unwrap_or(false) {
        hide_popover(app);
        return;
    }

    // The click that focused away from the popover arrives here a moment after the
    // focus loss hid it. Opening again would make the icon feel broken.
    if let Some(state) = app.try_state::<TrayState>() {
        if state.recently_hidden() {
            return;
        }
    }

    position_popover(&window, icon_pos, icon_size);
    let _ = window.show();
    let _ = window.set_focus();
}

/// position_popover places the window against the tray icon, inside the work area.
///
/// The order matters: the monitor is resolved first, because only the monitor knows
/// the scale factor. At 150% a logical 360x480 is 540x720 physical, and treating the
/// logical size as physical would leave the popover half off the screen and hanging
/// under the taskbar. `to_physical` is safe on both representations - it is the
/// identity for an already-physical rectangle and multiplies a logical one - so the
/// click's own coordinate space does not need to be guessed.
fn position_popover(window: &WebviewWindow, icon_pos: Position, icon_size: tauri::Size) {
    // Only a point is needed to pick the monitor, so this conversion is a formality;
    // if the click is logical it lands slightly off and the fallbacks cover it.
    let probe = icon_pos.to_physical::<f64>(1.0);

    // Match against the full monitor rectangle, not the work area: a tray icon lives
    // in the taskbar, which is exactly the part of the screen the work area excludes.
    let monitor = window
        .available_monitors()
        .ok()
        .and_then(|monitors| {
            monitors.into_iter().find(|monitor| {
                let x0 = f64::from(monitor.position().x);
                let y0 = f64::from(monitor.position().y);
                let x1 = x0 + f64::from(monitor.size().width);
                let y1 = y0 + f64::from(monitor.size().height);
                probe.x >= x0 && probe.x <= x1 && probe.y >= y0 && probe.y <= y1
            })
        })
        .or_else(|| window.current_monitor().ok().flatten())
        .or_else(|| window.primary_monitor().ok().flatten());

    let Some(monitor) = monitor else {
        // No monitor information: park it somewhere sane rather than not at all.
        let _ = window.set_position(PhysicalPosition::new(100.0, 100.0));
        return;
    };

    let scale = monitor.scale_factor();
    let anchor = icon_pos.to_physical::<f64>(scale);
    let icon = icon_size.to_physical::<f64>(scale);

    // A window that has never been shown may report 0x0, so the configured logical
    // size is the fallback rather than a zero-height popup.
    let popup = match window.outer_size() {
        Ok(size) if size.width > 0 && size.height > 0 => {
            (f64::from(size.width), f64::from(size.height))
        }
        _ => (360.0 * scale, 480.0 * scale),
    };
    let (popup_w, popup_h) = popup;

    let work = monitor.work_area();
    let work_x = f64::from(work.position.x);
    let work_y = f64::from(work.position.y);
    let work_w = f64::from(work.size.width);
    let work_h = f64::from(work.size.height);

    // The icon's own centre, so the popover is centred on it rather than on the
    // icon's left edge.
    let icon_center_x = anchor.x + icon.width / 2.0;
    let icon_center_y = anchor.y + icon.height / 2.0;
    let icon_is_near_bottom = icon_center_y > work_y + work_h / 2.0;
    let margin = EDGE_MARGIN * scale;

    // A taskbar along the bottom means the icon sits near the bottom: put the
    // popover above it. A taskbar along the top means the opposite.
    let x = icon_center_x - popup_w / 2.0;
    let y = if icon_is_near_bottom {
        anchor.y - popup_h - margin
    } else {
        anchor.y + icon.height + margin
    };

    // Clamp inside the work area, so the popover never covers the taskbar or runs
    // off an edge. `max` keeps the near edge winning on a screen too small for both
    // margins, which is better than inverting the range.
    let x = x.clamp(work_x + margin, (work_x + work_w - popup_w - margin).max(work_x + margin));
    let y = y.clamp(work_y + margin, (work_y + work_h - popup_h - margin).max(work_y + margin));

    let _ = window.set_position(PhysicalPosition::new(x.round() as i32, y.round() as i32));
}

/// watch_focus hides the popover whenever it loses focus, which is what makes
/// clicking anywhere else dismiss it.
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
