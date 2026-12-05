//! `fzt --pane` (Go: app/fzt's pane.go and world.go): the picker put in
//! front of the person from a program with no terminal of its own, such as
//! a Claude session's shell. fzt asks the world (ordos) for a split under the
//! pane it runs in (the request's caller, which the world finds from fzt's
//! process), runs itself there with the same flags, waits for that process
//! to end, and prints its answer and returns its exit code as if it had run
//! here. The split reads the input and writes its answer, errors and exit
//! code in a folder of its own (`--pane-io`). It runs no command program and
//! reads no TMUX variable.

use std::io::Write;
use std::path::{Path, PathBuf};

use at_language::{
    Caller, FieldRef, OptionScope, OptionSet, PaneId, PaneSplit, Program, Query, Record, Size,
    SplitDirection, Target, Value, World, field_ref, size, target, value,
};

pub const PANE_IN: &str = "in";
pub const PANE_OUT: &str = "out";
pub const PANE_ERR: &str = "err";
pub const PANE_CODE: &str = "code";
/// Holds the asking fzt's process ID.
pub const PANE_CALLER: &str = "caller";

/// Whether an argument is `--pane` or `-pane`, with or without a value.
pub fn is_pane_flag(a: &str) -> bool {
    let rest = a.strip_prefix("--pane").or_else(|| a.strip_prefix("-pane"));
    matches!(rest, Some(r) if r.is_empty() || r.starts_with('='))
}

/// `--pane-io <dir>` (internal to --pane): the folder and the other arguments.
pub fn pane_io_arg(args: &[String]) -> Option<(String, Vec<String>)> {
    for (i, a) in args.iter().enumerate() {
        if a == "--" {
            break;
        }
        for name in ["--pane-io", "-pane-io"] {
            if a == name && i + 1 < args.len() {
                let mut rest = args[..i].to_vec();
                rest.extend_from_slice(&args[i + 2..]);
                return Some((args[i + 1].clone(), rest));
            }
            if let Some(v) = a.strip_prefix(&format!("{name}=")) {
                let mut rest = args[..i].to_vec();
                rest.extend_from_slice(&args[i + 1..]);
                return Some((v.to_string(), rest));
            }
        }
    }
    None
}

/// Whether --pane is among the flags.
pub fn has_pane(args: &[String]) -> bool {
    args.iter()
        .take_while(|a| *a != "--")
        .any(|a| is_pane_flag(a) && !a.ends_with("=false"))
}

/// Whether the menu comes from --yaml, which the split loads itself.
pub fn has_yaml(args: &[String]) -> bool {
    args.iter().take_while(|a| *a != "--").any(|a| {
        a == "--yaml" || a == "-yaml" || a.starts_with("--yaml=") || a.starts_with("-yaml=")
    })
}

/// The split's flags: these, without --pane.
pub fn pane_args(args: &[String]) -> Vec<String> {
    args.iter()
        .take_while(|a| *a != "--")
        .filter(|a| !is_pane_flag(a))
        .cloned()
        .collect()
}

/// The split fits the list: a row per line plus the frame, between 8 rows
/// and half the pane it splits, `total` rows high (0: unknown).
pub fn pane_height(total: i64, rows: usize) -> i64 {
    let h = rows as i64 + 7; // border, search box, padding
    if total <= 0 {
        return h.max(8);
    }
    h.min(total / 2).max(8)
}

/// A failure of --pane: what whoever ran fzt is shown, and the fixed wording
/// the log keeps.
pub struct Failed {
    pub shown: String,
    pub logged: &'static str,
}

fn failed(shown: impl Into<String>, logged: &'static str) -> Failed {
    Failed {
        shown: shown.into(),
        logged,
    }
}

fn caller_target() -> Target {
    Target {
        target: Some(target::Target::Caller(Caller {})),
    }
}

fn pane_target(id: u32) -> Target {
    Target {
        target: Some(target::Target::Pane(PaneId { id })),
    }
}

fn known(f: at_language::Field) -> FieldRef {
    FieldRef {
        field: Some(field_ref::Field::Known(f as i32)),
    }
}

/// A field's value in a record.
fn lookup(r: &Record, f: at_language::Field) -> Option<&value::Value> {
    r.values
        .iter()
        .find(|v| v.field.as_ref() == Some(&known(f)))
        .and_then(|v| v.value.as_ref())
        .and_then(|v| v.value.as_ref())
}

fn number(r: &Record, f: at_language::Field) -> i64 {
    match lookup(r, f) {
        Some(value::Value::Number(n)) => *n,
        _ => 0,
    }
}

/// The pane this fzt runs in and its height in rows.
fn caller_pane(w: &World) -> Result<(u32, i64), String> {
    let r = w
        .query(Query {
            target: Some(caller_target()),
            fields: vec![
                known(at_language::Field::PaneId),
                known(at_language::Field::PaneHeight),
            ],
        })
        .map_err(|e| e.to_string())?;
    let pane = match lookup(&r, at_language::Field::PaneId) {
        Some(value::Value::Pane(p)) => p.id,
        _ => return Err("the world gave no pane".into()),
    };
    Ok((pane, number(&r, at_language::Field::PaneHeight)))
}

/// Runs fzt with `args` in a split under the pane this fzt runs in, `lines`
/// as its input (None with --yaml, which the split loads from the same
/// folder), and returns its exit code once the split's fzt has ended.
pub fn run_in_pane(
    program: Vec<String>,
    args: &[String],
    lines: Option<&[String]>,
) -> Result<i32, Failed> {
    if !cfg!(windows) {
        return Err(failed(
            "--pane works on Windows only",
            "--pane on an unsupported system",
        ));
    }
    let mine = World::connect_caller().map_err(|e| {
        failed(
            format!("--pane runs fzt in a split, and the world isn't there: {e}"),
            "--pane outside the world",
        )
    })?;
    let w = mine.world;
    let (pane, height) = caller_pane(&w).map_err(|e| {
        failed(
            format!(
                "--pane runs fzt in a split, and this isn't running in a pane of the world: {e}"
            ),
            "--pane outside a pane",
        )
    })?;
    let dir = make_temp_dir().map_err(|e| {
        failed(
            format!("can't make the --pane folder: {e}"),
            "--pane couldn't make its folder",
        )
    })?;
    let rows = lines.map_or(0, <[String]>::len);
    let result = split_and_wait(
        &w,
        pane,
        pane_height(height, rows),
        program,
        &dir,
        args,
        lines.unwrap_or(&[]),
    );
    let _ = std::fs::remove_dir_all(&dir);
    w.close();
    result
}

/// A new folder `fzt-pane-<n>` in the temporary folder (Go: os.MkdirTemp).
fn make_temp_dir() -> std::io::Result<PathBuf> {
    let base = std::env::temp_dir();
    let seed = std::time::SystemTime::now()
        .duration_since(std::time::UNIX_EPOCH)
        .map_or(0, |d| d.as_nanos() as u64)
        ^ u64::from(std::process::id());
    for i in 0..10000u64 {
        let dir = base.join(format!(
            "fzt-pane-{}",
            seed.wrapping_add(i.wrapping_mul(2654435761)) % 10_000_000_000
        ));
        match std::fs::create_dir(&dir) {
            Ok(()) => return Ok(dir),
            Err(e) if e.kind() == std::io::ErrorKind::AlreadyExists => continue,
            Err(e) => return Err(e),
        }
    }
    Err(std::io::Error::other("no free name for the --pane folder"))
}

fn split_and_wait(
    w: &World,
    pane: u32,
    height: i64,
    mut program: Vec<String>,
    dir: &Path,
    args: &[String],
    lines: &[String],
) -> Result<i32, Failed> {
    let input = lines.join("\n");
    std::fs::write(dir.join(PANE_IN), input).map_err(|e| {
        failed(
            format!("can't write the --pane input: {e}"),
            "--pane couldn't write its input",
        )
    })?;
    std::fs::write(dir.join(PANE_CALLER), std::process::id().to_string()).map_err(|e| {
        failed(
            format!("can't write the --pane input: {e}"),
            "--pane couldn't write its input",
        )
    })?;
    let cwd = std::env::current_dir()
        .map(|d| d.to_string_lossy().into_owned())
        .unwrap_or_default();
    program.extend_from_slice(args);
    program.push("--pane-io".into());
    program.push(dir.to_string_lossy().into_owned());
    let split = w
        .pane_split(PaneSplit {
            target: Some(pane_target(pane)),
            direction: SplitDirection::SplitBelow as i32,
            size: Some(Size {
                size: Some(size::Size::Cells(height as u32)),
            }),
            program: Some(Program {
                argv: program,
                working_directory: cwd,
                ..Default::default()
            }),
            ..Default::default()
        })
        .map_err(|e| {
            failed(
                format!("the world couldn't open the split: {e}"),
                "--pane: the world couldn't open the split",
            )
        })?;
    let id = split.pane.map_or(0, |p| p.id);
    // A restore brings the split back as a shell, never as this checklist,
    // whose folder will be gone.
    let _ = w.option_set(OptionSet {
        scope: OptionScope::Pane as i32,
        target: Some(pane_target(id)),
        name: "@session-set-shell".into(),
        value: Some(Value {
            value: Some(value::Value::Text("1".into())),
        }),
        ..Default::default()
    });
    let r = w
        .query(Query {
            target: Some(pane_target(id)),
            fields: vec![known(at_language::Field::PanePid)],
        })
        .map_err(|e| {
            failed(
                format!("the world didn't say which process the split runs: {e}"),
                "--pane: no process for the split",
            )
        })?;
    let pid = number(&r, at_language::Field::PanePid) as u32;
    wait_for_process(pid).map_err(|e| {
        failed(
            format!("can't wait for the split's fzt: {e}"),
            "--pane couldn't wait for its split",
        )
    })?;
    if let Ok(answer) = std::fs::read(dir.join(PANE_OUT)) {
        let _ = std::io::stdout().write_all(&answer);
    }
    if let Ok(text) = std::fs::read(dir.join(PANE_ERR)) {
        let _ = std::io::stderr().write_all(&text);
    }
    let Ok(text) = std::fs::read_to_string(dir.join(PANE_CODE)) else {
        // Its pane was closed, or it died, before it could answer.
        return Err(failed(
            "the split closed without an answer",
            "--pane: the split closed without an answer",
        ));
    };
    text.parse::<i32>().map_err(|_| {
        failed(
            format!("the split's exit code {text:?} isn't a number"),
            "--pane: bad exit code",
        )
    })
}

/// Returns once process `pid` has ended. Windows lets any process wait on
/// another's handle, so the split's end is an event, never a poll. A process
/// already gone can't be opened, and counts as ended.
#[cfg(windows)]
pub fn wait_for_process(pid: u32) -> Result<(), String> {
    use windows_sys::Win32::Foundation::{CloseHandle, WAIT_FAILED};
    use windows_sys::Win32::System::Threading::{
        INFINITE, OpenProcess, PROCESS_SYNCHRONIZE, WaitForSingleObject,
    };
    // SAFETY: a handle opened here is waited on and closed here.
    unsafe {
        let h = OpenProcess(PROCESS_SYNCHRONIZE, 0, pid);
        if h.is_null() {
            return Ok(());
        }
        let r = WaitForSingleObject(h, INFINITE);
        CloseHandle(h);
        if r == WAIT_FAILED {
            return Err(std::io::Error::last_os_error().to_string());
        }
    }
    Ok(())
}

/// Outside Windows fzt can't wait for a process that isn't its child.
#[cfg(not(windows))]
pub fn wait_for_process(_pid: u32) -> Result<(), String> {
    Err("--pane works on Windows only".into())
}
