//! Finding or starting Vane's core, and knowing whether we may stop it.
//!
//! The distinction that matters is ownership. A core this app started is one this
//! app may stop. A core that was already running - because a user started it from a
//! terminal, or because another copy of the UI is attached to it - must survive this
//! app exiting, or closing the window would kill the proxy for everything on the
//! machine.
//!
//! Two habits keep this safe on a machine that is being used for real work:
//!
//!   * A development build always passes `--no-system-proxy`, so no test of the UI
//!     can point WinINet at a proxy that is about to exit.
//!   * The HTTP probe is a hand-written loopback request, not a client crate. It
//!     only ever talks to 127.0.0.1, it needs no TLS, and it is 40 lines rather than
//!     a dependency tree.

use std::fs;
use std::io::{Read, Write};
use std::net::{SocketAddr, TcpStream, ToSocketAddrs};
use std::path::{Path, PathBuf};
use std::process::{Child, Command, Stdio};
use std::sync::Mutex;
use std::time::{Duration, Instant};

use serde::{Deserialize, Serialize};

/// What the UI needs to reach the core.
#[derive(Debug, Clone, Serialize, Deserialize)]
pub struct CoreConnection {
    /// host:port, no scheme.
    pub endpoint: String,
    pub token: String,
    /// True when this app started the core and is therefore allowed to stop it.
    pub managed: bool,
}

/// The subset of runtime.json this app reads. Field names match the Go side.
#[derive(Debug, Deserialize)]
struct RuntimeFile {
    #[serde(rename = "pid")]
    _pid: u32,
    #[serde(rename = "apiEndpoint")]
    api_endpoint: String,
    #[serde(rename = "apiToken")]
    api_token: String,
}

/// The manager holds the child handle, if any, and the connection the UI uses.
pub struct CoreManager {
    state: Mutex<State>,
}

struct State {
    connection: Option<CoreConnection>,
    child: Option<Child>,
    shutdown_requested: bool,
    /// Why the last discovery attempt failed, if it did. The UI shows this instead
    /// of waiting forever on a poll that will never be satisfied.
    startup_error: Option<String>,
}

impl CoreManager {
    pub fn new() -> Self {
        CoreManager {
            state: Mutex::new(State {
                connection: None,
                child: None,
                shutdown_requested: false,
                startup_error: None,
            }),
        }
    }

    /// status is what the webview polls while the core boots.
    ///
    /// Three answers, three meanings: a connection means go, an error means the
    /// startup failed and the message is worth showing, and `None` means still
    /// working - keep waiting. Collapsing these into one `Option` would leave the UI
    /// unable to tell "slow" from "broken".
    pub fn status(&self) -> Result<Option<CoreConnection>, String> {
        let Ok(state) = self.state.lock() else {
            return Err("the core manager lock is poisoned".to_string());
        };
        if let Some(connection) = &state.connection {
            return Ok(Some(connection.clone()));
        }
        match &state.startup_error {
            Some(error) => Err(error.clone()),
            None => Ok(None),
        }
    }

    /// set_error records a startup failure for the UI to report.
    pub fn set_error(&self, error: String) {
        if let Ok(mut state) = self.state.lock() {
            state.startup_error = Some(error);
        }
    }

    /// discover_or_start finds a running core, or starts one and waits for it.
    ///
    /// It is called once at startup, off the main thread, so the window can paint
    /// while the engine comes up.
    pub fn discover_or_start(&self) -> Result<CoreConnection, String> {
        // A core that is already running is preferred: starting a second one would
        // fight over the port and the data directory.
        if let Some(connection) = read_running_core() {
            if probe(&connection.endpoint, &connection.token, Duration::from_millis(1500)) {
                self.set_connection(connection.clone());
                return Ok(connection);
            }
            // A stale runtime.json is a file, not a running core. Left in place: the
            // core that owns the data directory may replace it on its next start.
        }

        let started = self.start_owned_core()?;
        // A success after an earlier failure must not leave the old error behind: the
        // UI would keep showing a failure for a core that is now serving.
        if let Ok(mut state) = self.state.lock() {
            state.startup_error = None;
        }
        Ok(started)
    }

    /// start_owned_core launches vane-core.exe and waits for it to answer.
    fn start_owned_core(&self) -> Result<CoreConnection, String> {
        let exe = find_core_exe()?;
        let data_dir = data_dir();
        let assets = find_assets_dir(&exe);

        let mut command = Command::new(&exe);
        command
            .arg("--data-dir")
            .arg(&data_dir)
            .arg("--assets-dir")
            .arg(&assets)
            // Never a console window: mihomo is a console program and would flash
            // one, and vane-core would keep one in the taskbar.
            .stdout(Stdio::null())
            .stderr(Stdio::null());

        // The safety rule of the whole development mode. A debug build, or a run
        // with VANE_DEV_SAFE set, must not touch this machine's proxy: the UI being
        // tested may be closed at any moment, and a proxy left pointing at a dead
        // port is a machine with no internet.
        let dev_safe = cfg!(debug_assertions) || std::env::var("VANE_DEV_SAFE").is_ok();
        if dev_safe {
            command.arg("--no-system-proxy");
        }

        #[cfg(windows)]
        {
            use std::os::windows::process::CommandExt;
            // CREATE_NO_WINDOW = 0x08000000.
            command.creation_flags(0x0800_0000);
        }

        let child = command
            .spawn()
            .map_err(|err| format!("could not start {}: {err}", exe.display()))?;

        // Track the child immediately so quitting during the 20s startup wait still
        // terminates the spawned core instead of stranding an orphan process.
        {
            if let Ok(mut state) = self.state.lock() {
                if state.shutdown_requested {
                    drop(state);
                    let mut c = child;
                    let _ = c.kill();
                    let _ = c.wait();
                    return Err("application is shutting down".to_string());
                }
                state.child = Some(child);
            }
        }

        // Wait for runtime.json and a healthy controller. A fresh core takes about a
        // second to compile its config and start the engine; 20 s is generous, and
        // failing sooner than that would turn a slow disk into an error.
        let deadline = Instant::now() + Duration::from_secs(20);
        let mut last_error = String::from("runtime.json never appeared");
        while Instant::now() < deadline {
            if let Ok(mut state) = self.state.lock() {
                if state.shutdown_requested {
                    return Err("application is shutting down".to_string());
                }
                if let Some(child) = state.child.as_mut() {
                    if let Ok(Some(status)) = child.try_wait() {
                        state.child = None;
                        return Err(format!("vane-core exited before it was ready ({status})"));
                    }
                } else {
                    return Err("vane-core was stopped before becoming ready".to_string());
                }
            }
            if let Some(connection) = read_running_core() {
                if probe(&connection.endpoint, &connection.token, Duration::from_millis(1200)) {
                    let owned = CoreConnection {
                        managed: true,
                        ..connection
                    };
                    if !self.set_connection_if_active(owned.clone()) {
                        if let Ok(mut state) = self.state.lock() {
                            if let Some(mut child) = state.child.take() {
                                drop(state);
                                let _ = http_post(&owned.endpoint, &owned.token, "/v1/shutdown", Duration::from_secs(2));
                                let _ = child.kill();
                                let _ = child.wait();
                            }
                        }
                        return Err("application is shutting down".to_string());
                    }
                    return Ok(owned);
                }
                last_error = "the core started but its API did not answer".to_string();
            }
            std::thread::sleep(Duration::from_millis(200));
        }

        // A core that never came up must not be left running.
        if let Ok(mut state) = self.state.lock() {
            if let Some(mut child) = state.child.take() {
                let _ = child.kill();
                let _ = child.wait();
            }
        }
        Err(format!("vane-core did not become ready: {last_error}"))
    }

    fn set_connection(&self, connection: CoreConnection) {
        if let Ok(mut state) = self.state.lock() {
            state.connection = Some(connection);
        }
    }

    fn set_connection_if_active(&self, connection: CoreConnection) -> bool {
        if let Ok(mut state) = self.state.lock() {
            if state.shutdown_requested {
                return false;
            }
            state.connection = Some(connection);
            return true;
        }
        false
    }

    /// shutdown_if_managed stops the core, and only if this app started it.
    ///
    /// An external core is left alone on purpose: a user who started `vane-core` by
    /// hand, or another UI attached to it, did not ask for it to end when this window
    /// closes.
    pub fn shutdown_if_managed(&self) {
        let (managed, endpoint, token, child_opt) = {
            let Ok(mut state) = self.state.lock() else { return };
            state.shutdown_requested = true;
            let pair = match &state.connection {
                Some(connection) if connection.managed => (
                    true,
                    connection.endpoint.clone(),
                    connection.token.clone(),
                ),
                _ => (false, String::new(), String::new()),
            };
            (pair.0, pair.1, pair.2, state.child.take())
        };
        let mut shutdown_sent = false;
        if managed {
            // Ask politely first, so the core restores the machine's proxy and stops its
            // engine in order.
            shutdown_sent =
                http_post(&endpoint, &token, "/v1/shutdown", Duration::from_secs(3)).is_some();
        } else if child_opt.is_some() {
            if let Some(rt) = read_running_core() {
                shutdown_sent =
                    http_post(&rt.endpoint, &rt.token, "/v1/shutdown", Duration::from_secs(2))
                        .is_some();
            }
        }

        // Stop any spawned child handle held by CoreManager without holding state mutex.
        if let Some(mut child) = child_opt {
            if shutdown_sent {
                let wait_secs = if managed { 8 } else { 2 };
                let deadline = Instant::now() + Duration::from_secs(wait_secs);
                loop {
                    match child.try_wait() {
                        Ok(Some(_)) => return,
                        Ok(None) if Instant::now() < deadline => {
                            std::thread::sleep(Duration::from_millis(100));
                        }
                        Ok(None) | Err(_) => break,
                    }
                }
            }
            let _ = child.kill();
            let _ = child.wait();
        }
    }

    /// request_shutdown_fast asks the core to shut down and returns immediately.
    ///
    /// This is the session-end path (WM_ENDSESSION). The window procedure answers
    /// WM_QUERYENDSESSION at once and must not block there, so cleanup runs only when
    /// the session really is ending, and it only needs the core to receive
    /// `/v1/shutdown` (which restores WinINet and stops the engine on its own). The
    /// core is a separate process, so it finishes that work even after the shell exits.
    /// A short 1.5 s timeout keeps the shutdown itself from being held up.
    pub fn request_shutdown_fast(&self) {
        let pair = {
            let Ok(state) = self.state.lock() else { return };
            match &state.connection {
                Some(connection) => Some((connection.endpoint.clone(), connection.token.clone())),
                None => None,
            }
        };
        if let Some((endpoint, token)) = pair {
            let _ = http_post(&endpoint, &token, "/v1/shutdown", Duration::from_millis(1500));
        }
    }

    /// api_get_json reads a JSON endpoint from the active core over loopback.
    pub fn api_get_json(&self, path: &str, timeout: Duration) -> Option<serde_json::Value> {
        let (endpoint, token) = {
            let Ok(state) = self.state.lock() else { return None };
            let conn = state.connection.as_ref()?;
            (conn.endpoint.clone(), conn.token.clone())
        };
        let mut stream = connect(&endpoint, timeout)?;
        // HTTP/1.0 suppresses chunked transfer encoding from Go net/http.
        let request = format!(
            "GET {path} HTTP/1.0\r\nHost: {endpoint}\r\nAuthorization: Bearer {token}\r\nConnection: close\r\n\r\n"
        );
        stream.write_all(request.as_bytes()).ok()?;
        let mut raw = Vec::new();
        stream.read_to_end(&mut raw).ok()?;
        let text = String::from_utf8_lossy(&raw);
        let (head, body) = text.split_once("\r\n\r\n")?;
        let status_line = head.lines().next().unwrap_or("");
        let status_code = status_line
            .split_whitespace()
            .nth(1)
            .and_then(|s| s.parse::<u16>().ok())?;
        if !(200..300).contains(&status_code) {
            return None;
        }
        serde_json::from_str(body).ok()
    }

    /// api_post_json sends a JSON POST to the active core over loopback.
    pub fn api_post_json(
        &self,
        path: &str,
        body: &serde_json::Value,
        timeout: Duration,
    ) -> Option<u16> {
        let (endpoint, token) = {
            let Ok(state) = self.state.lock() else { return None };
            let conn = state.connection.as_ref()?;
            (conn.endpoint.clone(), conn.token.clone())
        };
        let encoded = serde_json::to_string(body).ok()?;
        let mut stream = connect(&endpoint, timeout)?;
        let request = format!(
            "POST {path} HTTP/1.1\r\nHost: {endpoint}\r\nAuthorization: Bearer {token}\r\nContent-Type: application/json\r\nContent-Length: {}\r\nConnection: close\r\n\r\n{encoded}",
            encoded.len()
        );
        stream.write_all(request.as_bytes()).ok()?;
        read_status(&mut stream)
    }
}

/// data_dir is where runtime.json lives: %LOCALAPPDATA%\Vane, overridable for a
/// development run that must not touch the real data.
pub fn data_dir() -> PathBuf {
    if let Ok(dir) = std::env::var("VANE_DATA_DIR") {
        return PathBuf::from(dir);
    }
    if let Ok(base) = std::env::var("LOCALAPPDATA") {
        return Path::new(&base).join("Vane");
    }
    PathBuf::from(".vane")
}

/// read_running_core reads runtime.json, if there is one.
fn read_running_core() -> Option<CoreConnection> {
    let path = data_dir().join("runtime.json");
    let body = fs::read_to_string(&path).ok()?;
    let parsed: RuntimeFile = serde_json::from_str(&body).ok()?;
    if parsed.api_endpoint.is_empty() || parsed.api_token.is_empty() {
        return None;
    }
    Some(CoreConnection {
        endpoint: parsed.api_endpoint,
        token: parsed.api_token,
        managed: false,
    })
}

/// find_core_exe looks for vane-core.exe beside this executable, then in the
/// repository's build output, so a development run finds the binary it just built.
fn find_core_exe() -> Result<PathBuf, String> {
    let mut candidates: Vec<PathBuf> = Vec::new();

    if let Ok(exe) = std::env::current_exe() {
        if let Some(dir) = exe.parent() {
            candidates.push(dir.join("vane-core.exe"));
            candidates.push(dir.join("bin").join("vane-core.exe"));
        }
    }
    #[cfg(debug_assertions)]
    {
        // A development run: the workspace's own build output.
        candidates.push(PathBuf::from(r"E:\vane\desktop\src-tauri\bin\vane-core.exe"));
        candidates.push(PathBuf::from(r"E:\vane\resources\bin\vane-core.exe"));
    }

    for candidate in candidates {
        if candidate.is_file() {
            return Ok(candidate);
        }
    }
    Err("找不到 vane-core.exe；请先运行 scripts/build-win.ps1".to_string())
}

/// find_assets_dir locates the rule data and the engine.
///
/// A portable copy is a folder holding the executables beside `resources\`, so that
/// comes first, then the shell's own directory, then the repository's resources
/// directory for a development run. Getting this wrong is not fatal - the core reports
/// which asset it is missing - but it is the difference between a working first run
/// and an error a user has to diagnose.
fn find_assets_dir(core_exe: &Path) -> PathBuf {
    let mut candidates: Vec<PathBuf> = Vec::new();
    if let Some(dir) = core_exe.parent() {
        candidates.push(dir.join("resources"));
    }
    if let Ok(exe) = std::env::current_exe() {
        if let Some(dir) = exe.parent() {
            candidates.push(dir.join("resources"));
        }
    }
    #[cfg(debug_assertions)]
    {
        candidates.push(PathBuf::from(r"E:\vane\resources"));
    }

    for candidate in candidates {
        if candidate.join("bin").join("mihomo.exe").is_file()
            && candidate.join("geo").join("geoip.metadb").is_file()
        {
            return candidate;
        }
    }
    PathBuf::from("resources")
}

/// probe asks the core whether it is alive, over a hand-written loopback request.
///
/// A `GET /v1/snapshot` with the bearer token is the strongest check available: it
/// proves the port is ours, the token is current and the app behind it is serving. A
/// bare TCP connect would pass against a stale listener.
fn probe(endpoint: &str, token: &str, timeout: Duration) -> bool {
    let response = http_get(endpoint, token, "/v1/snapshot", timeout);
    matches!(response, Some(status) if status == 200)
}

/// http_get performs a minimal HTTP/1.1 GET and returns the status code.
fn http_get(endpoint: &str, token: &str, path: &str, timeout: Duration) -> Option<u16> {
    let mut stream = connect(endpoint, timeout)?;
    let request = format!(
        "GET {path} HTTP/1.1\r\nHost: {endpoint}\r\nAuthorization: Bearer {token}\r\nConnection: close\r\n\r\n"
    );
    stream.write_all(request.as_bytes()).ok()?;
    read_status(&mut stream)
}

/// http_post performs a minimal HTTP/1.1 POST with an empty JSON body.
fn http_post(endpoint: &str, token: &str, path: &str, timeout: Duration) -> Option<u16> {
    let mut stream = connect(endpoint, timeout)?;
    let body = "{}";
    let request = format!(
        "POST {path} HTTP/1.1\r\nHost: {endpoint}\r\nAuthorization: Bearer {token}\r\nContent-Type: application/json\r\nContent-Length: {}\r\nConnection: close\r\n\r\n{body}",
        body.len()
    );
    stream.write_all(request.as_bytes()).ok()?;
    read_status(&mut stream)
}

/// connect opens a loopback socket with a read and write timeout.
fn connect(endpoint: &str, timeout: Duration) -> Option<TcpStream> {
    let addr: SocketAddr = endpoint.to_socket_addrs().ok()?.next()?;
    // Never a name lookup beyond the address itself: this only ever talks to the
    // core, which is on loopback.
    let stream = TcpStream::connect_timeout(&addr, timeout).ok()?;
    stream.set_read_timeout(Some(timeout)).ok()?;
    stream.set_write_timeout(Some(timeout)).ok()?;
    Some(stream)
}

/// read_status reads enough of the response to take the status line.
fn read_status(stream: &mut TcpStream) -> Option<u16> {
    let mut buffer = [0u8; 512];
    let read = stream.read(&mut buffer).ok()?;
    let head = String::from_utf8_lossy(&buffer[..read]);
    // "HTTP/1.1 200 OK" — the status is the second token.
    let line = head.lines().next()?;
    line.split_whitespace().nth(1)?.parse().ok()
}

#[cfg(test)]
mod tests {
    //! The exit rule is the one thing in this file that can break a user's machine,
    //! so it is tested against a real socket rather than by reading the code: a
    //! portable browser-style double must not receive the shutdown, and a core this
    //! app started must.

    use super::*;
    use std::io::{BufRead, BufReader};
    use std::net::TcpListener;
    use std::sync::mpsc::{channel, Receiver};
    use std::time::Duration;

    /// A loopback listener that records the request it is sent.
    ///
    /// It reads the whole head - request line and headers up to the blank line - and
    /// answers with a 200, so a test can assert on any header rather than on whichever
    /// one happens to come second.
    fn fake_core() -> (String, Receiver<String>) {
        let listener = TcpListener::bind("127.0.0.1:0").expect("bind a test listener");
        let endpoint = listener.local_addr().expect("address").to_string();
        let (sender, receiver) = channel();

        std::thread::spawn(move || {
            // One connection is all the shutdown path makes.
            if let Ok((stream, _)) = listener.accept() {
                let mut reader = BufReader::new(stream.try_clone().expect("clone"));
                let mut head = String::new();
                loop {
                    let mut line = String::new();
                    match reader.read_line(&mut line) {
                        Ok(0) => break,
                        Ok(_) => {
                            let done = line.trim().is_empty();
                            head.push_str(&line);
                            if done {
                                break;
                            }
                        }
                        Err(_) => break,
                    }
                }
                let _ = sender.send(head);

                let mut writer = stream;
                let _ = writer.write_all(
                    b"HTTP/1.1 200 OK\r\nContent-Length: 2\r\nConnection: close\r\n\r\n{}",
                );
                let _ = writer.flush();
            }
        });

        (endpoint, receiver)
    }

    /// manager_with installs a connection without starting a core.
    fn manager_with(endpoint: &str, token: &str, managed: bool) -> CoreManager {
        let manager = CoreManager::new();
        manager.set_connection(CoreConnection {
            endpoint: endpoint.to_string(),
            token: token.to_string(),
            managed,
        });
        manager
    }

    #[test]
    fn an_external_core_is_never_shut_down() {
        let (endpoint, receiver) = fake_core();
        let manager = manager_with(&endpoint, "external-token", false);

        manager.shutdown_if_managed();

        // Nothing was sent: the listener would have produced a request line, and the
        // receive times out rather than blocking, which is the assertion itself.
        assert!(
            receiver.recv_timeout(Duration::from_millis(400)).is_err(),
            "an external core received a request; the UI must only detach from it"
        );
    }

    #[test]
    fn a_managed_core_receives_a_shutdown() {
        let (endpoint, receiver) = fake_core();
        let manager = manager_with(&endpoint, "owned-token", true);

        manager.shutdown_if_managed();

        let head = receiver
            .recv_timeout(Duration::from_secs(5))
            .expect("the managed core should have been asked to stop");
        assert!(
            head.starts_with("POST /v1/shutdown"),
            "expected a shutdown POST, got {head:?}"
        );
        assert!(
            head.contains("Authorization: Bearer owned-token"),
            "the shutdown should carry the token, got {head:?}"
        );
    }

    #[test]
    fn session_end_asks_even_an_external_core_to_restore() {
        // Unlike the normal quit, a session end must restore the machine's proxy even
        // for a core this app did not start: after reboot nothing may point WinINet at
        // a dead port.
        let (endpoint, receiver) = fake_core();
        let manager = manager_with(&endpoint, "external-token", false);

        manager.request_shutdown_fast();

        let head = receiver
            .recv_timeout(Duration::from_secs(5))
            .expect("session end should still POST a shutdown");
        assert!(
            head.starts_with("POST /v1/shutdown"),
            "expected a shutdown POST, got {head:?}"
        );
    }

    #[test]
    fn status_distinguishes_starting_from_failed() {
        let manager = CoreManager::new();
        assert!(
            matches!(manager.status(), Ok(None)),
            "a manager with no connection and no error is still starting"
        );

        manager.set_error("no runtime.json".to_string());
        assert_eq!(
            manager.status().unwrap_err(),
            "no runtime.json",
            "a recorded failure must be reported, not hidden behind None"
        );
    }
}
