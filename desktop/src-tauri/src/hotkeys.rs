//! Global Windows system hotkeys, stored in `%LOCALAPPDATA%\Vane\hotkeys.json`.
//!
//! RegisterHotKey / UnregisterHotKey bind to the main window's HWND on the GUI thread so
//! shortcuts work even when the window is hidden in the tray.

use std::collections::HashMap;
use std::path::{Path, PathBuf};
use std::sync::atomic::{AtomicIsize, AtomicU64, Ordering};
use std::time::Duration;

use serde::{Deserialize, Serialize};
use tauri::{AppHandle, Emitter, Manager};

pub const FILE_NAME: &str = "hotkeys.json";

const ID_TOGGLE_TAKEOVER: i32 = 1;
const ID_CYCLE_MODE: i32 = 2;
const ID_TOGGLE_WINDOW: i32 = 3;
const ID_COMMAND_PALETTE: i32 = 4;

static MAIN_HWND: AtomicIsize = AtomicIsize::new(0);
static TMP_SEQ: AtomicU64 = AtomicU64::new(0);

#[derive(Debug, Clone, Default, PartialEq, Eq, Serialize, Deserialize)]
pub struct HotkeyBindings {
    #[serde(default, rename = "toggleTakeover")]
    pub toggle_takeover: String,
    #[serde(default, rename = "cycleMode")]
    pub cycle_mode: String,
    #[serde(default, rename = "toggleWindow")]
    pub toggle_window: String,
    #[serde(default, rename = "openCommandPalette")]
    pub open_command_palette: String,
}

#[derive(Debug, Clone, Default, Serialize, Deserialize)]
pub struct HotkeyStatus {
    pub bindings: HotkeyBindings,
    pub errors: HashMap<String, String>,
}

fn default_path() -> PathBuf {
    crate::core_manager::data_dir().join(FILE_NAME)
}

pub fn read() -> HotkeyBindings {
    read_from(&default_path())
}

pub fn read_from(path: &Path) -> HotkeyBindings {
    std::fs::read_to_string(path)
        .ok()
        .and_then(|body| serde_json::from_str::<HotkeyBindings>(&body).ok())
        .unwrap_or_default()
}

pub fn write_to(path: &Path, bindings: &HotkeyBindings) -> Result<(), String> {
    let dir = path
        .parent()
        .ok_or_else(|| "hotkeys.json has no parent directory".to_string())?;
    std::fs::create_dir_all(dir).map_err(|err| format!("create data dir: {err}"))?;
    let body = serde_json::to_vec_pretty(bindings)
        .map_err(|err| format!("encode hotkeys: {err}"))?;
    let seq = TMP_SEQ.fetch_add(1, Ordering::Relaxed);
    let tmp = path.with_extension(format!("json.tmp-{}-{seq}", std::process::id()));
    std::fs::write(&tmp, &body).map_err(|err| format!("write temp hotkeys: {err}"))?;
    if let Err(err) = std::fs::rename(&tmp, path) {
        let _ = std::fs::remove_file(&tmp);
        return Err(format!("replace hotkeys: {err}"));
    }
    Ok(())
}

pub fn set_hwnd(raw: isize) {
    MAIN_HWND.store(raw, Ordering::SeqCst);
}

/// parse_accelerator converts strings like "Ctrl+Alt+T" into Win32 (modifiers, vk).
pub fn parse_accelerator(raw: &str) -> Result<(u32, u32), String> {
    use windows::Win32::UI::Input::KeyboardAndMouse::{
        MOD_ALT, MOD_CONTROL, MOD_NOREPEAT, MOD_SHIFT, MOD_WIN,
    };

    let trimmed = raw.trim();
    if trimmed.is_empty() {
        return Err("快捷键为空".to_string());
    }

    let mut mods: u32 = MOD_NOREPEAT.0;
    let mut key_token: Option<&str> = None;

    for part in trimmed.split('+') {
        let token = part.trim();
        if token.is_empty() {
            continue;
        }
        match token.to_ascii_lowercase().as_str() {
            "ctrl" | "control" => mods |= MOD_CONTROL.0,
            "alt" | "option" => mods |= MOD_ALT.0,
            "shift" => mods |= MOD_SHIFT.0,
            "win" | "super" | "meta" | "cmd" => mods |= MOD_WIN.0,
            _ => {
                if key_token.is_some() {
                    return Err(format!("不支持的组合键：{trimmed}"));
                }
                key_token = Some(token);
            }
        }
    }

    let Some(key) = key_token else {
        return Err(format!("缺少主键：{trimmed}"));
    };
    if mods == MOD_NOREPEAT.0 {
        return Err("全局快捷键至少需要一个修饰键（Ctrl / Alt / Shift / Win）".to_string());
    }

    let vk = parse_vk(key).ok_or_else(|| format!("不支持的按键：{key}"))?;
    Ok((mods, vk))
}

fn parse_vk(key: &str) -> Option<u32> {
    let upper = key.trim().to_ascii_uppercase();
    if upper.len() == 1 {
        let ch = upper.as_bytes()[0];
        if ch.is_ascii_uppercase() || ch.is_ascii_digit() {
            return Some(ch as u32);
        }
        return match ch as char {
            '-' => Some(0xBD),
            '=' => Some(0xBB),
            '[' => Some(0xDB),
            ']' => Some(0xDD),
            '\\' => Some(0xDC),
            ';' => Some(0xBA),
            '\'' => Some(0xDE),
            ',' => Some(0xBC),
            '.' => Some(0xBE),
            '/' => Some(0xBF),
            '`' => Some(0xC0),
            _ => None,
        };
    }
    if let Some(num) = upper.strip_prefix('F') {
        if let Ok(n) = num.parse::<u32>() {
            if (1..=12).contains(&n) {
                return Some(0x70 + (n - 1));
            }
        }
    }
    match upper.as_str() {
        "SPACE" => Some(0x20),
        "TAB" => Some(0x09),
        "ENTER" | "RETURN" => Some(0x0D),
        "ESC" | "ESCAPE" => Some(0x1B),
        "BACKSPACE" => Some(0x08),
        "INSERT" => Some(0x2D),
        "DELETE" | "DEL" => Some(0x2E),
        "HOME" => Some(0x24),
        "END" => Some(0x23),
        "PAGEUP" => Some(0x21),
        "PAGEDOWN" => Some(0x22),
        "LEFT" | "ARROWLEFT" => Some(0x25),
        "UP" | "ARROWUP" => Some(0x26),
        "RIGHT" | "ARROWRIGHT" => Some(0x27),
        "DOWN" | "ARROWDOWN" => Some(0x28),
        "MINUS" => Some(0xBD),
        "EQUAL" => Some(0xBB),
        "BRACKETLEFT" => Some(0xDB),
        "BRACKETRIGHT" => Some(0xDD),
        "BACKSLASH" => Some(0xDC),
        "SEMICOLON" => Some(0xBA),
        "QUOTE" => Some(0xDE),
        "COMMA" => Some(0xBC),
        "PERIOD" => Some(0xBE),
        "SLASH" => Some(0xBF),
        "BACKQUOTE" => Some(0xC0),
        _ => None,
    }
}

#[cfg(windows)]
fn apply_on_hwnd(bindings: &HotkeyBindings) -> HotkeyStatus {
    use windows::Win32::Foundation::HWND;
    use windows::Win32::UI::Input::KeyboardAndMouse::{
        RegisterHotKey, UnregisterHotKey, HOT_KEY_MODIFIERS,
    };

    let raw = MAIN_HWND.load(Ordering::SeqCst);
    let mut errors = HashMap::new();
    if raw == 0 {
        return HotkeyStatus {
            bindings: bindings.clone(),
            errors,
        };
    }
    let hwnd = HWND(raw as *mut core::ffi::c_void);

    unsafe {
        for id in [
            ID_TOGGLE_TAKEOVER,
            ID_CYCLE_MODE,
            ID_TOGGLE_WINDOW,
            ID_COMMAND_PALETTE,
        ] {
            let _ = UnregisterHotKey(Some(hwnd), id);
        }
    }

    let entries: [(&str, i32, &str); 4] = [
        ("toggleTakeover", ID_TOGGLE_TAKEOVER, &bindings.toggle_takeover),
        ("cycleMode", ID_CYCLE_MODE, &bindings.cycle_mode),
        ("toggleWindow", ID_TOGGLE_WINDOW, &bindings.toggle_window),
        (
            "openCommandPalette",
            ID_COMMAND_PALETTE,
            &bindings.open_command_palette,
        ),
    ];

    for (field, id, accel) in entries {
        let spec = accel.trim();
        if spec.is_empty() {
            continue;
        }
        match parse_accelerator(spec) {
            Ok((mods, vk)) => unsafe {
                if RegisterHotKey(Some(hwnd), id, HOT_KEY_MODIFIERS(mods), vk).is_err() {
                    errors.insert(
                        field.to_string(),
                        format!("快捷键「{spec}」已被其他程序占用，请更换"),
                    );
                }
            },
            Err(err) => {
                errors.insert(field.to_string(), err);
            }
        }
    }

    HotkeyStatus {
        bindings: bindings.clone(),
        errors,
    }
}

#[cfg(not(windows))]
fn apply_on_hwnd(bindings: &HotkeyBindings) -> HotkeyStatus {
    HotkeyStatus {
        bindings: bindings.clone(),
        errors: HashMap::new(),
    }
}

/// apply_and_save persists bindings and registers them on the main GUI thread.
pub fn apply_and_save(app: &AppHandle, bindings: HotkeyBindings) -> Result<HotkeyStatus, String> {
    let normalised = HotkeyBindings {
        toggle_takeover: bindings.toggle_takeover.trim().to_string(),
        cycle_mode: bindings.cycle_mode.trim().to_string(),
        toggle_window: bindings.toggle_window.trim().to_string(),
        open_command_palette: bindings.open_command_palette.trim().to_string(),
    };
    write_to(&default_path(), &normalised)?;

    let (tx, rx) = std::sync::mpsc::channel();
    let copy = normalised.clone();
    if app
        .run_on_main_thread(move || {
            let _ = tx.send(apply_on_hwnd(&copy));
        })
        .is_err()
    {
        return Ok(apply_on_hwnd(&normalised));
    }

    rx.recv_timeout(Duration::from_secs(2))
        .map_err(|_| "注册全局快捷键超时".to_string())
}

/// restore_on_startup loads saved hotkeys and registers them on the main window HWND.
pub fn restore_on_startup() {
    let saved = read();
    let _ = apply_on_hwnd(&saved);
}

/// unregister_all clears all registered global hotkeys before exit.
pub fn unregister_all() {
    #[cfg(windows)]
    {
        use windows::Win32::Foundation::HWND;
        use windows::Win32::UI::Input::KeyboardAndMouse::UnregisterHotKey;
        let raw = MAIN_HWND.load(Ordering::SeqCst);
        if raw != 0 {
            let hwnd = HWND(raw as *mut core::ffi::c_void);
            unsafe {
                for id in [
                    ID_TOGGLE_TAKEOVER,
                    ID_CYCLE_MODE,
                    ID_TOGGLE_WINDOW,
                    ID_COMMAND_PALETTE,
                ] {
                    let _ = UnregisterHotKey(Some(hwnd), id);
                }
            }
        }
    }
}

/// handle_hotkey executes the action associated with WM_HOTKEY wParam id.
pub fn handle_hotkey(app: &AppHandle, id: i32) {
    match id {
        ID_TOGGLE_WINDOW => {
            if let Some(window) = app.get_webview_window("main") {
                let visible = window.is_visible().unwrap_or(false);
                let focused = window.is_focused().unwrap_or(false);
                if visible && focused {
                    crate::window_state::capture_and_save(&window);
                    let _ = window.hide();
                } else {
                    crate::tray::show_main(app);
                }
            }
        }
        ID_COMMAND_PALETTE => {
            crate::tray::show_main(app);
            let _ = app.emit("vane://open-command-palette", ());
        }
        ID_TOGGLE_TAKEOVER => {
            let app = app.clone();
            std::thread::spawn(move || {
                let Some(state) = app.try_state::<crate::MainState>() else {
                    return;
                };
                let Some(snap) = state.core.api_get_json("/v1/snapshot", Duration::from_secs(2)) else {
                    return;
                };
                let enabled = snap
                    .get("takeover")
                    .and_then(|t| t.get("enabled"))
                    .and_then(|v| v.as_bool())
                    .unwrap_or(false);
                let body = serde_json::json!({ "enabled": !enabled });
                let _ = state.core.api_post_json("/v1/takeover", &body, Duration::from_secs(4));
            });
        }
        ID_CYCLE_MODE => {
            let app = app.clone();
            std::thread::spawn(move || {
                let Some(state) = app.try_state::<crate::MainState>() else {
                    return;
                };
                let Some(snap) = state.core.api_get_json("/v1/snapshot", Duration::from_secs(2)) else {
                    return;
                };
                let cur = snap
                    .get("mode")
                    .and_then(|v| v.as_str())
                    .unwrap_or("rule");
                let next = match cur {
                    "rule" => "global",
                    "global" => "direct",
                    _ => "rule",
                };
                let body = serde_json::json!({ "mode": next });
                let _ = state.core.api_post_json("/v1/mode", &body, Duration::from_secs(3));
            });
        }
        _ => {}
    }
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn parses_standard_accelerators() {
        let (mods, vk) = parse_accelerator("Ctrl+Alt+T").expect("Ctrl+Alt+T");
        assert!(mods != 0 && vk == b'T' as u32);

        let (mods2, vk2) = parse_accelerator("Ctrl+Shift+F12").expect("Ctrl+Shift+F12");
        assert!(mods2 != 0 && vk2 == 0x7B);

        assert!(parse_accelerator("T").is_err(), "bare key without modifier must fail");
        assert!(parse_accelerator("Ctrl+Alt").is_err(), "missing main key must fail");
    }

    #[test]
    fn round_trips_hotkeys_file() {
        let dir = std::env::temp_dir().join(format!("vane-hotkeys-{}", std::process::id()));
        std::fs::create_dir_all(&dir).unwrap();
        let path = dir.join(FILE_NAME);
        let expected = HotkeyBindings {
            toggle_takeover: "Ctrl+Alt+T".to_string(),
            cycle_mode: "Ctrl+Alt+M".to_string(),
            toggle_window: "Ctrl+Alt+V".to_string(),
            open_command_palette: "Ctrl+Alt+K".to_string(),
        };
        write_to(&path, &expected).expect("write");
        assert_eq!(read_from(&path), expected);
        let _ = std::fs::remove_file(&path);
        let _ = std::fs::remove_dir(&dir);
    }
}
