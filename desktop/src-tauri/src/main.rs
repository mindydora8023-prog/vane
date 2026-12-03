// A release build is a window, not a console: without this, launching the app from
// Explorer would open a console beside it.
#![cfg_attr(not(debug_assertions), windows_subsystem = "windows")]

fn main() {
    vane_lib::run()
}
