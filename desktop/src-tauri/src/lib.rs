//! The shell: one main window, one popover, one core.
//!
//! Lifetime rules, which are the reason this file exists:
//!
//!   * Closing the main window hides it. A proxy client whose window close means
//!     "stop proxying" is a client nobody leaves running.
//!   * Quitting, from the tray or from the OS, stops the core only if this app
//!     started it. An external core outlives the window.
//!   * The popover never takes focus at startup and is never created on demand, so
//!     the first click shows content rather than a flash of background.

mod autostart;
mod core_manager;
mod launch_prefs;
mod session;
mod startup;
mod tray;
mod window_state;

use std::sync::{Arc, Mutex};
use std::time::{Duration, Instant};

use tauri::{AppHandle, Emitter, Manager, RunEvent, Theme, WindowEvent};
use tauri_plugin_single_instance::init as single_instance;

use core_manager::{CoreConnection, CoreManager};

/// MainState is what every command and the exit handler reach for.
pub struct MainState {
    core: Arc<CoreManager>,
    /// Set when the app is on its way out, so a close request does not hide.
    quitting: std::sync::atomic::AtomicBool,
}

/// The commands the UI calls.
///
/// `get_core_connection` returns the endpoint and token. The token is in the
/// response because the webview needs it to call the API; it is never logged here,
/// and never written to a file by this side.
#[tauri::command]
fn get_core_connection(
    state: tauri::State<'_, MainState>,
) -> Result<Option<CoreConnection>, String> {
    state.core.status()
}

#[tauri::command]
fn show_main_window(app: AppHandle) {
    tray::show_main(&app);
}

#[tauri::command]
fn hide_tray_window(app: AppHandle) {
    tray::hide_popover(&app);
}

#[tauri::command]
fn window_minimize(app: AppHandle) {
    if let Some(window) = app.get_webview_window("main") {
        let _ = window.minimize();
    }
}

#[tauri::command]
fn window_toggle_maximize(app: AppHandle) -> bool {
    if let Some(window) = app.get_webview_window("main") {
        let maximized = window.is_maximized().unwrap_or(false);
        if maximized {
            let _ = window.unmaximize();
        } else {
            let _ = window.maximize();
        }
        return window.is_maximized().unwrap_or(!maximized);
    }
    false
}

#[tauri::command]
fn window_is_maximized(app: AppHandle) -> bool {
    app.get_webview_window("main")
        .and_then(|window| window.is_maximized().ok())
        .unwrap_or(false)
}

#[tauri::command]
fn window_hide_main(app: AppHandle) {
    if let Some(window) = app.get_webview_window("main") {
        window_state::capture_and_save(&window);
        let _ = window.hide();
    }
}

#[tauri::command]
fn set_tray_status(app: AppHandle, health: String, method: String, enabled: bool) {
    tray::update_status(&app, &health, &method, enabled);
}

#[cfg(windows)]
fn read_windows_system_theme() -> &'static str {
    use winreg::enums::HKEY_CURRENT_USER;
    use winreg::RegKey;
    let hkcu = RegKey::predef(HKEY_CURRENT_USER);
    if let Ok(key) = hkcu.open_subkey("Software\\Microsoft\\Windows\\CurrentVersion\\Themes\\Personalize") {
        if let Ok(val) = key.get_value::<u32, _>("AppsUseLightTheme") {
            return if val != 0 { "light" } else { "dark" };
        }
    }
    "dark"
}

#[cfg(not(windows))]
fn read_windows_system_theme() -> &'static str {
    "dark"
}

#[tauri::command]
fn get_system_theme() -> String {
    read_windows_system_theme().to_string()
}

#[tauri::command]
fn set_window_theme(app: AppHandle, theme: String) -> String {
    // When "system" is selected, clear any explicit WebView2 theme override via `None`
    // so Windows OS appearance changes propagate natively, and resolve the actual OS
    // light/dark setting directly from HKCU\...\Personalize\AppsUseLightTheme.
    let (target, resolved) = match theme.as_str() {
        "light" => (Some(Theme::Light), "light"),
        "dark" => (Some(Theme::Dark), "dark"),
        _ => (None, read_windows_system_theme()),
    };
    let bg = if resolved == "light" {
        tauri::window::Color(255, 255, 255, 255)
    } else {
        tauri::window::Color(0, 0, 0, 255)
    };
    if let Some(main) = app.get_webview_window("main") {
        let _ = main.set_theme(target);
        let _ = main.set_background_color(Some(bg));
    }
    if let Some(popover) = app.get_webview_window("tray") {
        let _ = popover.set_theme(target);
        let _ = popover.set_background_color(Some(bg));
    }
    let _ = app.emit("vane://theme-changed", resolved);
    resolved.to_string()
}

/// quit_app is the tray menu's Quit and the popover's own exit button.
#[tauri::command]
fn quit_app(app: AppHandle) {
    request_quit(&app);
}

/// request_quit marks the app as quitting and asks it to exit, so the close handler
/// does not turn the request into a hide.
pub fn request_quit(app: &AppHandle) {
    if let Some(state) = app.try_state::<MainState>() {
        state
            .quitting
            .store(true, std::sync::atomic::Ordering::SeqCst);
    }
    app.exit(0);
}

/// handle_session_end is the Windows shutdown / sign-out path (WM_QUERYENDSESSION).
///
/// The core is asked to stop, which restores WinINet before anything else. This runs
/// even when the core is external: after a reboot nothing may point the machine's
/// proxy at a port that is about to disappear.
pub fn handle_session_end(app: &AppHandle) {
    if let Some(state) = app.try_state::<MainState>() {
        state
            .quitting
            .store(true, std::sync::atomic::Ordering::SeqCst);
        state.core.request_shutdown_fast();
    }
}

/// get_autostart reports the current HKCU\...\Run command for Vane, if any.
#[tauri::command]
fn get_autostart() -> Result<Option<String>, String> {
    autostart::current()
}

/// set_autostart writes or removes the login entry.
///
/// It always uses the executable that is running now, so after an upgrade the entry
/// points at the installed binary. `silent` adds `--silent` to the command line.
#[tauri::command]
fn set_autostart(enabled: bool, silent: bool) -> Result<Option<String>, String> {
    let exe = std::env::current_exe().map_err(|err| format!("current_exe: {err}"))?;
    autostart::apply(&exe, enabled, silent)
}

/// get_launch_prefs reads the two login switches from local.json.
#[tauri::command]
fn get_launch_prefs() -> launch_prefs::LaunchPrefs {
    launch_prefs::read()
}

/// set_launch_prefs writes them back, editing only those two keys.
#[tauri::command]
fn set_launch_prefs(prefs: launch_prefs::LaunchPrefs) -> Result<launch_prefs::LaunchPrefs, String> {
    launch_prefs::write(prefs)
}

pub fn run() {
    let flags = startup::parse(std::env::args().skip(1));
    let core = Arc::new(CoreManager::new());
    let core_for_setup = core.clone();

    let app = tauri::Builder::default()
        // A second launch must show the first window, not start a second proxy.
        // No turbofish: `init` takes a runtime and a closure type, and naming only the
        // runtime makes the closure unnameable. Inference gets both from `Builder`.
        .plugin(single_instance(|app, _argv, _cwd| {
            tray::show_main(app);
        }))
        .manage(MainState {
            core,
            quitting: std::sync::atomic::AtomicBool::new(false),
        })
        .invoke_handler(tauri::generate_handler![
            get_core_connection,
            show_main_window,
            hide_tray_window,
            window_minimize,
            window_toggle_maximize,
            window_is_maximized,
            window_hide_main,
            set_tray_status,
            get_system_theme,
            set_window_theme,
            quit_app,
            get_autostart,
            set_autostart,
            get_launch_prefs,
            set_launch_prefs,
        ])
        .setup(move |app| {
            let handle = app.handle().clone();

            // Keep the login entry in step with the saved preference on every launch.
            // This repairs a Run value that still names an older install path after an
            // upgrade, adds or drops --silent to match the silent switch, and removes a
            // stale entry when autostart is off. It runs regardless of which tab the
            // user opens, so the registry always mirrors local.json.
            #[cfg(windows)]
            {
                if let Ok(exe) = std::env::current_exe() {
                    let prefs = launch_prefs::read();
                    let _ = autostart::apply(&exe, prefs.auto_start, prefs.silent_start);
                }
            }

            // Discover or start the core off the main thread, so the window paints
            // while the engine boots. The UI's first snapshot comes over the socket.
            let core = core_for_setup.clone();
            std::thread::spawn(move || match core.discover_or_start() {
                Ok(connection) => {
                    eprintln!(
                        "vane: using core at {} (managed: {})",
                        connection.endpoint, connection.managed
                    );
                }
                Err(err) => {
                    // Not fatal: the UI shows the error and the user can start a core
                    // themselves, after which a reload reconnects. The message is kept
                    // so the webview's poll can stop waiting and say what went wrong.
                    eprintln!("vane: no core available: {err}");
                    core.set_error(err);
                }
            });

            app.manage(tray::TrayState::new());
            tray::build(&handle)?;

            // The popover is watched from the start, so a focus loss on a window the
            // user has not opened yet costs nothing.
            if let Some(popover) = app.get_webview_window("tray") {
                tray::watch_focus(&popover);
                // Belt and braces against a flash: it is configured hidden, and it is
                // hidden again here.
                let _ = popover.hide();
            }

            // Restore persisted window geometry before showing, and persist on close/resize/move.
            if let Some(main) = app.get_webview_window("main") {
                window_state::restore(&handle, &main);
                session::install(&handle, &main);
                let handle = handle.clone();
                let last_saved = Mutex::new(None::<Instant>);
                let last_maximized = Mutex::new(main.is_maximized().unwrap_or(false));
                main.on_window_event(move |event| match event {
                    WindowEvent::CloseRequested { api, .. } => {
                        if let Some(window) = handle.get_webview_window("main") {
                            window_state::capture_and_save(&window);
                        }
                        let quitting = handle
                            .try_state::<MainState>()
                            .map(|state| state.quitting.load(std::sync::atomic::Ordering::SeqCst))
                            .unwrap_or(false);
                        if !quitting {
                            api.prevent_close();
                            if let Some(window) = handle.get_webview_window("main") {
                                let _ = window.hide();
                            }
                        }
                    }
                    WindowEvent::Focused(false) => {
                        if let Some(window) = handle.get_webview_window("main") {
                            window_state::capture_and_save(&window);
                        }
                    }
                    WindowEvent::Resized(_) | WindowEvent::Moved(_) => {
                        if let Some(window) = handle.get_webview_window("main") {
                            let is_max = window.is_maximized().unwrap_or(false);
                            if let Ok(mut prev) = last_maximized.lock() {
                                if *prev != is_max {
                                    *prev = is_max;
                                    let _ = window.emit("vane://window-maximized", is_max);
                                }
                            }
                            let should_save = last_saved
                                .lock()
                                .map(|mut slot| {
                                    let due = slot
                                        .map(|t| t.elapsed() >= Duration::from_millis(450))
                                        .unwrap_or(true);
                                    if due {
                                        *slot = Some(Instant::now());
                                    }
                                    due
                                })
                                .unwrap_or(false);
                            if should_save {
                                window_state::capture_and_save(&window);
                            }
                        }
                    }
                    _ => {}
                });
            }

            // A silent start (the login entry with --silent) stays in the tray and
            // never shows the window, so nothing flashes at sign-in. Any other launch
            // shows it. The window is created hidden in tauri.conf.json, so there is
            // no visible frame before this point.
            if !flags.silent {
                if let Some(main) = app.get_webview_window("main") {
                    let _ = main.show();
                    let _ = main.set_focus();
                }
            }

            Ok(())
        })
        .build(tauri::generate_context!())
        .expect("failed to build the Vane shell");

    app.run(|handle, event| {
        if let RunEvent::Exit = event {
            if let Some(window) = handle.get_webview_window("main") {
                window_state::capture_and_save(&window);
            }
            // The one place the core is stopped, and it stops only a core this app
            // started. An external core is left running on purpose.
            if let Some(state) = handle.try_state::<MainState>() {
                state.core.shutdown_if_managed();
            }
        }
    });
}
