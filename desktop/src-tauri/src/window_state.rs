//! Window position and size persistence, owned solely by the desktop shell.
//!
//! Stored in `%LOCALAPPDATA%\Vane\window-state.json` so `vane-core` never touches
//! or overwrites it and WebDAV sync never carries screen geometry across machines.

use std::path::{Path, PathBuf};
use std::sync::atomic::{AtomicU64, Ordering};

use serde::{Deserialize, Serialize};
use tauri::{AppHandle, LogicalSize, PhysicalPosition, Position, Size, WebviewWindow};

static TMP_SEQ: AtomicU64 = AtomicU64::new(0);

pub const FILE_NAME: &str = "window-state.json";
pub const FIXED_WIDTH: u32 = 1140;
pub const FIXED_HEIGHT: u32 = 740;
const MIN_WIDTH: u32 = 1020;
const MIN_HEIGHT: u32 = 660;

#[derive(Debug, Clone, Copy, Default, PartialEq, Eq, Serialize, Deserialize)]
pub struct WindowState {
    pub x: i32,
    pub y: i32,
    pub width: u32,
    pub height: u32,
    #[serde(default)]
    pub maximized: bool,
}

fn default_path() -> PathBuf {
    crate::core_manager::data_dir().join(FILE_NAME)
}

pub fn read_from(path: &Path) -> Option<WindowState> {
    let body = std::fs::read_to_string(path).ok()?;
    let state = serde_json::from_str::<WindowState>(&body).ok()?;
    if state.width < MIN_WIDTH || state.height < MIN_HEIGHT {
        return None;
    }
    Some(state)
}

pub fn write_to(path: &Path, state: WindowState) -> Result<(), String> {
    let dir = path
        .parent()
        .ok_or_else(|| "window-state.json has no parent directory".to_string())?;
    std::fs::create_dir_all(dir).map_err(|err| format!("create data dir: {err}"))?;

    let body = serde_json::to_vec_pretty(&state).map_err(|err| format!("encode window-state: {err}"))?;
    let seq = TMP_SEQ.fetch_add(1, Ordering::Relaxed);
    let tmp = path.with_extension(format!("json.tmp-{}-{seq}", std::process::id()));
    std::fs::write(&tmp, &body).map_err(|err| format!("write temp window-state: {err}"))?;
    if let Err(err) = std::fs::rename(&tmp, path) {
        let _ = std::fs::remove_file(&tmp);
        return Err(format!("replace window-state: {err}"));
    }
    Ok(())
}

/// restore locks the window to its fixed 16:10 proportion (1120x700 logical) and
/// restores the last saved position if it lands cleanly inside an active monitor.
pub fn restore(app: &AppHandle, window: &WebviewWindow) {
    let _ = window.set_size(Size::Logical(LogicalSize::new(
        FIXED_WIDTH as f64,
        FIXED_HEIGHT as f64,
    )));

    let Some(state) = read_from(&default_path()) else {
        let _ = window.center();
        return;
    };

    let monitors = match app.available_monitors() {
        Ok(list) if !list.is_empty() => list,
        _ => return,
    };

    let matched = monitors.iter().find(|monitor| {
        let work = monitor.work_area();
        let scale = monitor.scale_factor().max(1.0);
        let phys_w = (FIXED_WIDTH as f64 * scale).round() as i32;
        let phys_h = (FIXED_HEIGHT as f64 * scale).round() as i32;
        let wx = work.position.x;
        let wy = work.position.y;
        let ww = work.size.width as i32;
        let wh = work.size.height as i32;
        let center_x = state.x.saturating_add(phys_w / 2);
        let center_y = state.y.saturating_add(phys_h / 2);
        let center_ok = center_x >= wx && center_x < wx + ww && center_y >= wy && center_y < wy + wh;
        let corner_ok = state.x >= wx - 80
            && state.x < wx + ww - 80
            && state.y >= wy - 20
            && state.y < wy + wh - 60;
        center_ok || corner_ok
    });

    let Some(monitor) = matched else {
        let _ = window.center();
        return;
    };

    let work = monitor.work_area();
    let scale = monitor.scale_factor().max(1.0);
    let phys_w = (FIXED_WIDTH as f64 * scale).round() as i32;
    let phys_h = (FIXED_HEIGHT as f64 * scale).round() as i32;
    let max_x = work.position.x + (work.size.width as i32 - phys_w).max(0);
    let max_y = work.position.y + (work.size.height as i32 - phys_h).max(0);
    let clamped_x = state.x.clamp(work.position.x, max_x);
    let clamped_y = state.y.clamp(work.position.y, max_y);

    let _ = window.set_position(Position::Physical(PhysicalPosition::new(clamped_x, clamped_y)));
}

/// capture_and_save persists the window's position alongside the fixed logical size.
pub fn capture_and_save(window: &WebviewWindow) {
    if window.is_minimized().unwrap_or(false) {
        return;
    }
    let Ok(pos) = window.outer_position() else {
        return;
    };
    let _ = write_to(
        &default_path(),
        WindowState {
            x: pos.x,
            y: pos.y,
            width: FIXED_WIDTH,
            height: FIXED_HEIGHT,
            maximized: false,
        },
    );
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn missing_or_undersized_state_returns_none() {
        let dir = std::env::temp_dir().join(format!("vane-wstate-miss-{}", std::process::id()));
        let path = dir.join(FILE_NAME);
        let _ = std::fs::remove_file(&path);
        assert!(read_from(&path).is_none());

        std::fs::create_dir_all(&dir).unwrap();
        write_to(
            &path,
            WindowState {
                x: 10,
                y: 20,
                width: 300,
                height: 200,
                maximized: false,
            },
        )
        .unwrap();
        assert!(read_from(&path).is_none());

        let _ = std::fs::remove_file(&path);
        let _ = std::fs::remove_dir(&dir);
    }

    #[test]
    fn round_trips_valid_window_state() {
        let dir = std::env::temp_dir().join(format!("vane-wstate-rt-{}", std::process::id()));
        let path = dir.join(FILE_NAME);
        let expected = WindowState {
            x: 180,
            y: 90,
            width: 1440,
            height: 900,
            maximized: true,
        };
        write_to(&path, expected).expect("write");
        assert_eq!(read_from(&path), Some(expected));

        let _ = std::fs::remove_file(&path);
        let _ = std::fs::remove_dir(&dir);
    }
}
