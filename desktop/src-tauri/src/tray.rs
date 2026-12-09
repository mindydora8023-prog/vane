//! The notification-area icon and what its clicks do.
//!
//! A proxy client lives in the tray: the window is a thing you open to look at it,
//! and the tray icon is what stays. So:
//!
//!   * Left single click toggles the quick popover anchored right above the tray icon.
//!   * Left double click shows the main window and hides the popover.
//!   * The right-click menu offers 打开快捷面板, 打开主界面, live takeover readout, and 退出 Vane.
//!   * The tray icon dynamically renders a crisp status badge (off / sysproxy / TUN / degraded / error).

use std::sync::{
    atomic::{AtomicBool, Ordering},
    Mutex,
};
use std::time::{Duration, Instant};

use serde::Deserialize;
use tauri::{
    image::Image,
    menu::{Menu, MenuItem},
    tray::{MouseButton, MouseButtonState, TrayIconBuilder, TrayIconEvent},
    AppHandle, Manager, PhysicalPosition, WebviewWindow, WindowEvent,
};

const POPOVER_LOGICAL_WIDTH: f64 = 360.0;
const POPOVER_LOGICAL_HEIGHT: f64 = 500.0;
const POPOVER_MARGIN_LOGICAL: f64 = 8.0;
const FOCUS_REOPEN_DEBOUNCE: Duration = Duration::from_millis(220);

/// TrayState holds the status menu handle, base RGBA icon, and last focus-hide timestamp.
pub struct TrayState {
    status_item: Mutex<Option<MenuItem<tauri::Wry>>>,
    last_hidden_at: Mutex<Option<Instant>>,
    base_icon: Mutex<Option<(Vec<u8>, u32, u32)>>,
    has_live_status: AtomicBool,
}

impl TrayState {
    pub fn new() -> Self {
        TrayState {
            status_item: Mutex::new(None),
            last_hidden_at: Mutex::new(None),
            base_icon: Mutex::new(None),
            has_live_status: AtomicBool::new(false),
        }
    }
}

/// build creates the tray icon and its menu.
pub fn build(app: &AppHandle) -> tauri::Result<()> {
    let popover_item = MenuItem::with_id(app, "popover", "打开快捷面板", true, None::<&str>)?;
    let open_item = MenuItem::with_id(app, "open", "打开主界面", true, None::<&str>)?;
    // Disabled: the status is shown, never chosen.
    let status_item = MenuItem::with_id(app, "status", takeover_label(), false, None::<&str>)?;
    let quit_item = MenuItem::with_id(app, "quit", "退出 Vane", true, None::<&str>)?;
    let menu = Menu::with_items(app, &[&popover_item, &open_item, &status_item, &quit_item])?;

    let mut builder = TrayIconBuilder::with_id("main")
        .tooltip("Vane")
        .menu(&menu)
        // The menu belongs to the right button; left click toggles the popover.
        .show_menu_on_left_click(false)
        .on_menu_event(|app, event| match event.id.as_ref() {
            "popover" => show_popover_default(app),
            "open" => {
                hide_popover(app);
                show_main(app);
            }
            "quit" => crate::request_quit(app),
            _ => {}
        })
        .on_tray_icon_event(|tray, event| {
            let app = tray.app_handle();
            match event {
                TrayIconEvent::Click {
                    button: MouseButton::Left,
                    button_state: MouseButtonState::Up,
                    position,
                    ..
                } => {
                    refresh_status(app);
                    toggle_popover(app, position);
                }
                TrayIconEvent::DoubleClick {
                    button: MouseButton::Left,
                    ..
                } => {
                    hide_popover(app);
                    show_main(app);
                }
                // Refresh before the menu paints, so the state line is current.
                TrayIconEvent::Click {
                    button: MouseButton::Right,
                    ..
                } => refresh_status(app),
                _ => {}
            }
        });

    if let Some(icon) = app.default_window_icon() {
        if let Some(state) = app.try_state::<TrayState>() {
            if let Ok(mut slot) = state.base_icon.lock() {
                *slot = Some((icon.rgba().to_vec(), icon.width(), icon.height()));
            }
        }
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

/// compose_status_icon renders an anti-aliased bottom-right status badge onto the base RGBA icon.
pub fn compose_status_icon(
    base_rgba: &[u8],
    width: u32,
    height: u32,
    health: &str,
    method: &str,
    enabled: bool,
) -> Vec<u8> {
    let mut out = base_rgba.to_vec();
    let expected = (width as usize)
        .saturating_mul(height as usize)
        .saturating_mul(4);
    if width == 0 || height == 0 || out.len() != expected {
        return out;
    }

    // Subtly desaturate when proxy takeover is disabled so "off" is clear at a glance.
    if !enabled && health != "error" {
        for px in out.chunks_exact_mut(4) {
            let lum = (0.299 * px[0] as f32 + 0.587 * px[1] as f32 + 0.114 * px[2] as f32)
                .clamp(0.0, 255.0);
            px[0] = (px[0] as f32 * 0.45 + lum * 0.55).round() as u8;
            px[1] = (px[1] as f32 * 0.45 + lum * 0.55).round() as u8;
            px[2] = (px[2] as f32 * 0.45 + lum * 0.55).round() as u8;
        }
    }

    let badge_rgb: [u8; 3] = match health {
        "error" => [240, 93, 108],
        "degraded" => [242, 169, 59],
        _ if enabled && method == "tun" => [34, 197, 139],
        _ if enabled => [82, 148, 255],
        _ => [128, 138, 154],
    };

    let min_dim = width.min(height) as f32;
    let r_dot = (min_dim * 0.20).max(3.0);
    let r_ring = r_dot + (min_dim * 0.038).max(1.0);
    let cx = width as f32 - r_ring - (min_dim * 0.03);
    let cy = height as f32 - r_ring - (min_dim * 0.03);

    for y in 0..height {
        for x in 0..width {
            let dx = x as f32 + 0.5 - cx;
            let dy = y as f32 + 0.5 - cy;
            let dist = (dx * dx + dy * dy).sqrt();
            if dist > r_ring + 0.75 {
                continue;
            }
            let idx = ((y * width + x) * 4) as usize;
            let ring_rgb = [22.0_f32, 26.0, 34.0];
            if dist <= r_dot - 0.5 {
                out[idx] = badge_rgb[0];
                out[idx + 1] = badge_rgb[1];
                out[idx + 2] = badge_rgb[2];
                out[idx + 3] = 255;
            } else if dist <= r_dot + 0.5 {
                let t = (r_dot + 0.5 - dist).clamp(0.0, 1.0);
                out[idx] = (badge_rgb[0] as f32 * t + ring_rgb[0] * (1.0 - t)).round() as u8;
                out[idx + 1] = (badge_rgb[1] as f32 * t + ring_rgb[1] * (1.0 - t)).round() as u8;
                out[idx + 2] = (badge_rgb[2] as f32 * t + ring_rgb[2] * (1.0 - t)).round() as u8;
                out[idx + 3] = 255;
            } else if dist <= r_ring - 0.5 {
                let cov = 0.82_f32;
                let bg_a = out[idx + 3] as f32 / 255.0;
                let out_a = cov + bg_a * (1.0 - cov);
                out[idx] = ((ring_rgb[0] * cov + out[idx] as f32 * bg_a * (1.0 - cov)) / out_a).round() as u8;
                out[idx + 1] = ((ring_rgb[1] * cov + out[idx + 1] as f32 * bg_a * (1.0 - cov)) / out_a).round() as u8;
                out[idx + 2] = ((ring_rgb[2] * cov + out[idx + 2] as f32 * bg_a * (1.0 - cov)) / out_a).round() as u8;
                out[idx + 3] = (out_a * 255.0).round().clamp(0.0, 255.0) as u8;
            } else {
                let cov = (r_ring + 0.75 - dist).clamp(0.0, 1.0) * 0.82;
                let bg_a = out[idx + 3] as f32 / 255.0;
                let out_a = cov + bg_a * (1.0 - cov);
                if out_a > 0.0 {
                    out[idx] = ((ring_rgb[0] * cov + out[idx] as f32 * bg_a * (1.0 - cov)) / out_a).round() as u8;
                    out[idx + 1] = ((ring_rgb[1] * cov + out[idx + 1] as f32 * bg_a * (1.0 - cov)) / out_a).round() as u8;
                    out[idx + 2] = ((ring_rgb[2] * cov + out[idx + 2] as f32 * bg_a * (1.0 - cov)) / out_a).round() as u8;
                    out[idx + 3] = (out_a * 255.0).round().clamp(0.0, 255.0) as u8;
                }
            }
        }
    }

    out
}

/// update_status updates the tray icon badge, tooltip, and right-click status line.
pub fn update_status(app: &AppHandle, health: &str, method: &str, enabled: bool) {
    let label = if !enabled {
        "接管状态：未接管"
    } else if health == "error" {
        "接管状态：运行异常"
    } else if health == "degraded" {
        "接管状态：状态降级"
    } else if method == "tun" {
        "接管状态：TUN 运行中"
    } else {
        "接管状态：系统代理运行中"
    };

    let tooltip = if !enabled {
        "Vane · 未接管"
    } else if health == "error" {
        "Vane · 运行异常"
    } else if health == "degraded" {
        "Vane · 状态降级"
    } else if method == "tun" {
        "Vane · TUN 虚拟网卡接管中"
    } else {
        "Vane · 系统代理接管中"
    };

    if let Some(state) = app.try_state::<TrayState>() {
        state.has_live_status.store(true, Ordering::Relaxed);
        if let Ok(slot) = state.status_item.lock() {
            if let Some(item) = slot.as_ref() {
                let _ = item.set_text(label);
            }
        }

        if let Some(tray) = app.tray_by_id("main") {
            let _ = tray.set_tooltip(Some(tooltip));
            if let Ok(icon_slot) = state.base_icon.lock() {
                if let Some((rgba, w, h)) = icon_slot.as_ref() {
                    let badged = compose_status_icon(rgba, *w, *h, health, method, enabled);
                    let _ = tray.set_icon(Some(Image::new_owned(badged, *w, *h)));
                }
            }
        }
    }
}

/// refresh_status re-reads local.json before the first live status push arrives.
fn refresh_status(app: &AppHandle) {
    if let Some(state) = app.try_state::<TrayState>() {
        if state.has_live_status.load(Ordering::Relaxed) {
            return;
        }
        let label = takeover_label();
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

/// show_popover_default opens the tray popover near the bottom-right corner of the primary monitor.
fn show_popover_default(app: &AppHandle) {
    if let Ok(Some(monitor)) = app.primary_monitor() {
        let work = monitor.work_area();
        let pos = PhysicalPosition::new(
            (work.position.x + work.size.width as i32 - 80) as f64,
            (work.position.y + work.size.height as i32 + 12) as f64,
        );
        toggle_popover(app, pos);
    }
}

/// toggle_popover opens or hides the tray popover anchored above the clicked tray icon.
pub fn toggle_popover(app: &AppHandle, click_pos: PhysicalPosition<f64>) {
    let Some(popover) = app.get_webview_window("tray") else {
        return;
    };

    if popover.is_visible().unwrap_or(false) {
        hide_popover(app);
        return;
    }

    if let Some(state) = app.try_state::<TrayState>() {
        if let Ok(slot) = state.last_hidden_at.lock() {
            if let Some(at) = *slot {
                if at.elapsed() < FOCUS_REOPEN_DEBOUNCE {
                    return;
                }
            }
        }
    }

    let monitor = app
        .available_monitors()
        .ok()
        .and_then(|monitors| {
            monitors.into_iter().find(|m| {
                let pos = m.position();
                let size = m.size();
                let cx = click_pos.x;
                let cy = click_pos.y;
                cx >= pos.x as f64
                    && cx < (pos.x + size.width as i32) as f64
                    && cy >= pos.y as f64
                    && cy < (pos.y + size.height as i32) as f64
            })
        })
        .or_else(|| popover.current_monitor().ok().flatten())
        .or_else(|| app.primary_monitor().ok().flatten());

    if let Some(monitor) = monitor {
        let work = monitor.work_area();
        let scale = monitor.scale_factor();
        let win_w = (POPOVER_LOGICAL_WIDTH * scale).round() as i32;
        let win_h = (POPOVER_LOGICAL_HEIGHT * scale).round() as i32;
        let margin = (POPOVER_MARGIN_LOGICAL * scale).round() as i32;

        let work_x = work.position.x;
        let work_y = work.position.y;
        let work_w = work.size.width as i32;
        let work_h = work.size.height as i32;

        let min_x = work_x + margin;
        let max_x = (work_x + work_w - win_w - margin).max(min_x);
        let target_x = (click_pos.x.round() as i32 - win_w / 2).clamp(min_x, max_x);

        let click_y = click_pos.y.round() as i32;
        let min_y = work_y + margin;
        let max_y = (work_y + work_h - win_h - margin).max(min_y);
        let target_y = if click_y >= work_y + work_h {
            max_y
        } else if click_y <= work_y {
            min_y
        } else {
            (click_y - win_h - margin).clamp(min_y, max_y)
        };

        let _ = popover.set_position(PhysicalPosition::new(target_x, target_y));
    }

    let _ = popover.show();
    let _ = popover.set_focus();
}

/// hide_popover hides the popover window.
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
                if let Some(state) = app.try_state::<TrayState>() {
                    if let Ok(mut slot) = state.last_hidden_at.lock() {
                        *slot = Some(Instant::now());
                    }
                }
                hide_popover(&app);
            }
        }
    });
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn compose_status_icon_draws_badge_without_oob() {
        let w = 32;
        let h = 32;
        let base = vec![40u8; (w * h * 4) as usize];

        let tun = compose_status_icon(&base, w, h, "ok", "tun", true);
        assert_eq!(tun.len(), base.len());
        // Bottom-right region around badge center should contain emerald green (34, 197, 139).
        assert!(tun.chunks_exact(4).any(|px| px[0] == 34 && px[1] == 197 && px[2] == 139));

        let err = compose_status_icon(&base, w, h, "error", "system-proxy", true);
        assert!(err.chunks_exact(4).any(|px| px[0] == 240 && px[1] == 93 && px[2] == 108));
    }
}
