//! The two Windows login preferences, in a file the desktop alone owns.
//!
//! "Start Vane when you sign in" and "start it in the tray" belong to one machine.
//! They live in `%LOCALAPPDATA%\Vane\desktop-prefs.json`, which only this desktop
//! writes: vane-core never reads or writes it, and it is not part of shared.json, so
//! it never travels through WebDAV sync.
//!
//! Keeping them out of local.json is deliberate. local.json is owned by vane-core,
//! which caches it in memory; any later save by the core would rewrite the file from
//! its cache and silently drop keys it does not model. A separate file removes that
//! double-writer race entirely.

use std::path::{Path, PathBuf};
use std::sync::atomic::{AtomicU64, Ordering};

use serde::{Deserialize, Serialize};

static TMP_SEQ: AtomicU64 = AtomicU64::new(0);

/// FILE_NAME is the desktop-only preferences file inside the data directory.
pub const FILE_NAME: &str = "desktop-prefs.json";

/// LaunchPrefs is the pair of switches.
#[derive(Debug, Clone, Copy, Default, PartialEq, Eq, Serialize, Deserialize)]
pub struct LaunchPrefs {
    #[serde(default, rename = "autoStart")]
    pub auto_start: bool,
    #[serde(default, rename = "silentStart")]
    pub silent_start: bool,
}

fn default_path() -> PathBuf {
    crate::core_manager::data_dir().join(FILE_NAME)
}

/// read loads the saved preferences, or both off when the file is missing or invalid.
pub fn read() -> LaunchPrefs {
    read_from(&default_path())
}

/// write stores the preferences to the default file.
pub fn write(prefs: LaunchPrefs) -> Result<LaunchPrefs, String> {
    write_to(&default_path(), prefs)
}

/// read_from loads from an explicit path. A missing or unparsable file reads as both
/// off, which is the safe default and avoids a dialog just to say "no preferences yet".
pub fn read_from(path: &Path) -> LaunchPrefs {
    std::fs::read_to_string(path)
        .ok()
        .and_then(|body| serde_json::from_str::<LaunchPrefs>(&body).ok())
        .unwrap_or_default()
}

/// write_to stores the preferences at an explicit path.
///
/// The file is this desktop's alone, so the whole document is written from the
/// struct: both booleans are always present, which makes the value read back exactly
/// what was saved. The write is atomic (temp file + rename), so a crash cannot leave a
/// truncated file.
pub fn write_to(path: &Path, prefs: LaunchPrefs) -> Result<LaunchPrefs, String> {
    let dir = path
        .parent()
        .ok_or_else(|| "desktop-prefs.json has no parent directory".to_string())?;
    std::fs::create_dir_all(dir).map_err(|err| format!("create data dir: {err}"))?;

    let body = serde_json::to_vec_pretty(&prefs).map_err(|err| format!("encode desktop-prefs: {err}"))?;
    let seq = TMP_SEQ.fetch_add(1, Ordering::Relaxed);
    let tmp = path.with_extension(format!("json.tmp-{}-{seq}", std::process::id()));
    std::fs::write(&tmp, &body).map_err(|err| format!("write temp desktop-prefs: {err}"))?;
    if let Err(err) = std::fs::rename(&tmp, path) {
        let _ = std::fs::remove_file(&tmp);
        return Err(format!("replace desktop-prefs: {err}"));
    }
    Ok(prefs)
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn missing_file_reads_as_both_off() {
        let dir = std::env::temp_dir().join(format!("vane-prefs-missing-{}", std::process::id()));
        let path = dir.join(FILE_NAME);
        let _ = std::fs::remove_file(&path);
        assert_eq!(read_from(&path), LaunchPrefs::default());
    }

    #[test]
    fn round_trips_through_the_file() {
        let dir = std::env::temp_dir().join(format!("vane-prefs-rt-{}", std::process::id()));
        std::fs::create_dir_all(&dir).unwrap();
        let path = dir.join(FILE_NAME);

        let saved = write_to(&path, LaunchPrefs { auto_start: true, silent_start: true }).expect("write");
        assert!(saved.auto_start && saved.silent_start);

        let loaded = read_from(&path);
        assert_eq!(loaded, LaunchPrefs { auto_start: true, silent_start: true });

        // The file names the keys the desktop expects, and nothing from local.json.
        let text = std::fs::read_to_string(&path).unwrap();
        assert!(text.contains("autoStart") && text.contains("silentStart"));
        assert!(!text.contains("mixedPort"));

        // Turning both off round-trips too, and the file says false rather than dropping.
        write_to(&path, LaunchPrefs::default()).unwrap();
        assert_eq!(read_from(&path), LaunchPrefs::default());

        let _ = std::fs::remove_file(&path);
        let _ = std::fs::remove_dir(&dir);
    }

    #[test]
    fn silent_preference_drives_the_autostart_command() {
        // The linkage the settings page relies on: a stored silent preference is what
        // turns into the --silent flag in the Run command.
        let prefs = LaunchPrefs { auto_start: true, silent_start: true };
        let command = crate::autostart::command_for(Path::new(r"C:\Vane\vane-desktop.exe"), prefs.silent_start);
        assert!(command.ends_with(" --silent"), "got {command}");
        let quiet = crate::autostart::command_for(Path::new(r"C:\Vane\vane-desktop.exe"), false);
        assert!(!quiet.contains("--silent"));
    }
}
