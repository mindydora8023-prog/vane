//! The "start Vane when you sign in" registry entry.
//!
//! Windows launches login items from
//! `HKCU\Software\Microsoft\Windows\CurrentVersion\Run`: one string value whose data
//! is a command line. Vane writes a value named `Vane` whose data is the installed
//! executable (quoted, because the install path contains spaces) plus `--silent`
//! when the user has silent start on.
//!
//! This module owns only the registry side. The matching preference lives in
//! local.json and is written by the core; the two are kept in step by the settings
//! page. Splitting them this way means the preference still saves if the shell is
//! not there to touch the registry.

/// Where login items live, relative to HKEY_CURRENT_USER.
pub const RUN_KEY: &str = r"Software\Microsoft\Windows\CurrentVersion\Run";

/// The value name Vane claims. It must be stable: it is how the entry is found and
/// removed at uninstall.
pub const VALUE_NAME: &str = "Vane";

/// command_for builds the command line stored in the Run value.
///
/// The path is always quoted: `%LOCALAPPDATA%\Programs\Vane` contains spaces, and an
/// unquoted path would be parsed as the program `C:\Users\...\AppData\Local\Programs`
/// with a stray argument. `--silent` is appended only when asked for.
pub fn command_for(exe: &std::path::Path, silent: bool) -> String {
    let path = exe.display().to_string();
    if silent {
        format!("\"{path}\" --silent")
    } else {
        format!("\"{path}\"")
    }
}

#[cfg(windows)]
mod win {
    use super::*;
    use winreg::enums::{HKEY_CURRENT_USER, KEY_READ, KEY_WRITE};
    use winreg::RegKey;

    fn run_key(write: bool) -> Result<RegKey, String> {
        let access = if write { KEY_READ | KEY_WRITE } else { KEY_READ };
        RegKey::predef(HKEY_CURRENT_USER)
            .open_subkey_with_flags(RUN_KEY, access)
            .map_err(|err| format!("open Run key: {err}"))
    }

    /// apply_named writes or removes a Run value by name.
    ///
    /// `enabled` writes `command_for(exe, silent)`; `!enabled` deletes the value. On
    /// success it returns the value that is now stored (`None` when removed), so a
    /// caller can confirm what the registry actually holds.
    pub fn apply_named(
        value_name: &str,
        exe: &std::path::Path,
        enabled: bool,
        silent: bool,
    ) -> Result<Option<String>, String> {
        let key = run_key(true)?;
        if enabled {
            let command = command_for(exe, silent);
            key.set_value(value_name, &command)
                .map_err(|err| format!("set {value_name}: {err}"))?;
            Ok(Some(command))
        } else {
            match key.delete_value(value_name) {
                Ok(()) => Ok(None),
                // Deleting a value that is not there is success, not failure: the
                // caller wanted it gone and it is.
                Err(err) if err.kind() == std::io::ErrorKind::NotFound => Ok(None),
                Err(err) => Err(format!("delete {value_name}: {err}")),
            }
        }
    }

    /// apply writes or removes Vane's own Run value.
    pub fn apply(exe: &std::path::Path, enabled: bool, silent: bool) -> Result<Option<String>, String> {
        apply_named(VALUE_NAME, exe, enabled, silent)
    }

    /// current reads Vane's Run value, if any.
    pub fn current() -> Result<Option<String>, String> {
        read_named(VALUE_NAME)
    }

    fn read_named(value_name: &str) -> Result<Option<String>, String> {
        let key = run_key(false)?;
        match key.get_value::<String, _>(value_name) {
            Ok(value) => Ok(Some(value)),
            Err(err) if err.kind() == std::io::ErrorKind::NotFound => Ok(None),
            Err(err) => Err(format!("read {value_name}: {err}")),
        }
    }

    #[cfg(test)]
    mod tests {
        use super::*;

        /// The production value name must never be touched by a test: a developer's
        /// own login item would go missing. Every test uses a pid-suffixed name and
        /// removes it again.
        fn test_value() -> String {
            format!("VaneSelfTest-{}", std::process::id())
        }

        #[test]
        fn writes_reads_and_removes_the_run_value() {
            let name = test_value();
            let exe = std::path::Path::new(r"C:\Users\test\AppData\Local\Programs\Vane\vane-desktop.exe");

            let written = apply_named(&name, exe, true, false).expect("write");
            assert_eq!(written.as_deref(), Some(r#""C:\Users\test\AppData\Local\Programs\Vane\vane-desktop.exe""#));
            assert_eq!(read_named(&name).expect("read").as_deref(), written.as_deref());

            // Turning silent on rewrites the same value with the flag appended.
            let written_silent = apply_named(&name, exe, true, true).expect("write silent");
            assert!(written_silent.expect("value").ends_with(" --silent"));
            assert!(read_named(&name).expect("read").unwrap().ends_with(" --silent"));

            assert_eq!(apply_named(&name, exe, false, false).expect("remove"), None);
            assert_eq!(read_named(&name).expect("read after remove"), None);

            // Removing again is a no-op, not an error.
            assert_eq!(apply_named(&name, exe, false, false).expect("remove twice"), None);
        }
    }
}

#[cfg(windows)]
pub use win::{apply, current};

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn command_is_quoted_and_flags_silent() {
        let exe = std::path::Path::new(r"C:\Program Files\Vane\vane-desktop.exe");
        assert_eq!(command_for(exe, false), r#""C:\Program Files\Vane\vane-desktop.exe""#);
        assert_eq!(
            command_for(exe, true),
            r#""C:\Program Files\Vane\vane-desktop.exe" --silent"#
        );
    }
}
