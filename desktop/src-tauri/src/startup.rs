//! Startup flags: how the shell was launched.
//!
//! The only flag that changes behaviour is `--silent` (alias `--minimized`). The
//! login entry writes it when the user has silent start on, and the shell must then
//! come up in the tray without ever showing (or flashing) the main window.
//!
//! Parsing lives in its own tiny module so it can be tested without a running Tauri
//! app: the flags come straight from the process arguments.

/// StartupFlags is what the command line asked for.
#[derive(Debug, Clone, Copy, Default, PartialEq, Eq)]
pub struct StartupFlags {
    /// Start hidden in the tray, never showing the main window.
    pub silent: bool,
}

/// parse reads the process arguments (without the program name).
///
/// Both spellings are accepted because the login entry and a person typing it by
/// hand may disagree, and a flag that silently does nothing is worse than one with
/// an alias.
pub fn parse<I, S>(args: I) -> StartupFlags
where
    I: IntoIterator<Item = S>,
    S: AsRef<str>,
{
    let mut silent = false;
    for arg in args {
        let arg = arg.as_ref();
        if arg == "--silent" || arg == "--minimized" {
            silent = true;
        }
    }
    StartupFlags { silent }
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn no_flags_means_visible() {
        assert!(!parse(["vane-desktop.exe"]).silent);
        assert!(!parse(["vane-desktop.exe", "--other"]).silent);
    }

    #[test]
    fn silent_is_recognised_in_both_spellings() {
        assert!(parse(["vane-desktop.exe", "--silent"]).silent);
        assert!(parse(["vane-desktop.exe", "--minimized"]).silent);
    }

    #[test]
    fn order_and_extra_flags_do_not_matter() {
        assert!(parse(["--silent", "vane-desktop.exe", "--foo"]).silent);
    }
}
