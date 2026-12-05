//! The Windows session-end hook.
//!
//! A system-proxy run points WinINet at Vane. If the machine shuts down or the user
//! signs out while that is true and Vane does not start again next boot, the machine
//! has no internet: WinINet still names 127.0.0.1:<port>, and nothing is listening
//! there. So the shell must put the proxy back before the session ends.
//!
//! Tauri's windowing layer (tao) does not expose WM_QUERYENDSESSION, and on
//! WM_ENDSESSION it calls `process::exit(0)` directly, which would skip the normal
//! `RunEvent::Exit` cleanup. To get in front of that, we subclass the main window's
//! window procedure.
//!
//! Timing is the whole point:
//!   * WM_QUERYENDSESSION is answered TRUE immediately and does no work, so Windows is
//!     never made to wait on us (a slow handler here is the classic "this app is
//!     preventing shutdown" prompt).
//!   * Only WM_ENDSESSION with wParam != 0 (the session really is ending, not a
//!     cancelled shutdown) does the cleanup: a single `/v1/shutdown` POST with a short
//!     1.5 s timeout. The core is a separate process and restores WinINet before it
//!     stops, so the work outlives this window even after we return.

use std::sync::atomic::{AtomicIsize, Ordering};
use std::sync::Mutex;

use windows::Win32::Foundation::{HWND, LPARAM, LRESULT, WPARAM};
use windows::Win32::UI::WindowsAndMessaging::{
    CallWindowProcW, DefWindowProcW, SetWindowLongPtrW, GWLP_WNDPROC, WM_ENDSESSION, WM_HOTKEY,
    WM_QUERYENDSESSION, WNDPROC,
};

/// The window procedure we replaced, so unhandled messages still reach tao.
static PREV_WNDPROC: AtomicIsize = AtomicIsize::new(0);
/// The app handle the window procedure reaches for on session end.
static APP: Mutex<Option<tauri::AppHandle>> = Mutex::new(None);

/// install subclasses the main window so it sees WM_QUERYENDSESSION and WM_HOTKEY.
pub fn install(app: &tauri::AppHandle, window: &tauri::WebviewWindow) {
    if let Ok(hwnd) = window.hwnd() {
        crate::hotkeys::set_hwnd(hwnd.0 as isize);
        if let Ok(mut slot) = APP.lock() {
            *slot = Some(app.clone());
        }
        unsafe {
            let replacement = session_wndproc as *const () as isize;
            let previous = SetWindowLongPtrW(hwnd, GWLP_WNDPROC, replacement);
            PREV_WNDPROC.store(previous, Ordering::SeqCst);
        }
    }
}

/// session_wndproc intercepts session-end and global hotkey messages and forwards the rest.
unsafe extern "system" fn session_wndproc(
    hwnd: HWND,
    msg: u32,
    wparam: WPARAM,
    lparam: LPARAM,
) -> LRESULT {
    if msg == WM_QUERYENDSESSION {
        // OK to end the session: answer at once, do no work here.
        return LRESULT(1);
    }
    if msg == WM_ENDSESSION {
        // wParam != 0 means the session really is ending (not cancelled). Only now do
        // the bounded proxy restore, so a cancelled shutdown costs nothing.
        if wparam.0 != 0 {
            notify_session_end();
        }
    }
    if msg == WM_HOTKEY {
        let app = APP.lock().ok().and_then(|slot| slot.clone());
        if let Some(app) = app {
            crate::hotkeys::handle_hotkey(&app, wparam.0 as i32);
        }
        return LRESULT(0);
    }

    let previous = PREV_WNDPROC.load(Ordering::SeqCst);
    if previous != 0 {
        let original: WNDPROC = std::mem::transmute(previous);
        CallWindowProcW(original, hwnd, msg, wparam, lparam)
    } else {
        DefWindowProcW(hwnd, msg, wparam, lparam)
    }
}

/// notify_session_end hands the request to the shell, without holding the app lock
/// across the core round-trip.
fn notify_session_end() {
    let app = APP.lock().ok().and_then(|slot| slot.clone());
    if let Some(app) = app {
        crate::handle_session_end(&app);
    }
}
