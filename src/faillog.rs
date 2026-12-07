//! fzt's failures in the file log-ship sends to the app log pile (Go:
//! internal/faillog). Every home PC can read the pile, so no caller hands
//! this a query, a pick, an item or a path. A line is one write, which keeps
//! it whole when several fzts fail at once, and the file rolls to
//! fzt.log.old past 1 MiB (logline's).

use std::fmt::Display;

/// Names a file to log to instead of the log the world hands the role (kb
/// world-owns-every-log; `%LOCALAPPDATA%\fzt\fzt.log` without the launcher): tests and
/// throwaway runs keep their lines out of the pile with it.
pub const ENV: &str = "FZT_LOG";

/// Logs one failure as an error line: `msg` is fixed wording, `kv` its
/// fields, then the program and fzt's version.
pub fn write(msg: &str, kv: &[(&str, &dyn Display)]) {
    let program = std::env::current_exe()
        .ok()
        .and_then(|p| p.file_name().map(|n| n.to_string_lossy().into_owned()))
        .unwrap_or_default();
    let version = buildinfo::version();
    let mut fields: Vec<(&str, &dyn Display)> = kv.to_vec();
    fields.push(("exe", &program));
    fields.push(("version", &version));
    logline::Logger::open("fzt", ENV).error(msg, &fields);
}

/// Runs `f`, and logs a panic in it before letting it carry on, so the
/// process dies as it always did (Go: Crash). A panic's message can hold
/// anything, so only a fixed string literal is logged as written; any
/// other is logged as "a panic".
pub fn crash_logged<T>(f: impl FnOnce() -> T) -> T {
    match std::panic::catch_unwind(std::panic::AssertUnwindSafe(f)) {
        Ok(v) => v,
        Err(payload) => {
            let what: &str = payload
                .downcast_ref::<&'static str>()
                .copied()
                .unwrap_or("a panic");
            write("crash", &[("error", &what)]);
            std::panic::resume_unwind(payload)
        }
    }
}
