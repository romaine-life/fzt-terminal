//! fzt: the interactive fuzzy picker over standard input or a YAML tree, in
//! Rust on the Rust fzt (ATT-139; Go: app/fzt and the picker package). The
//! picker itself is [`picker::main`], which fzt-automate's resident also
//! runs on a screen the sessions role draws; [`run`] is the `fzt` role,
//! which runs it in its terminal and adds `--pane`:
//!
//! ```text
//! $rows | fzt --tiered --checklist-col 3 --pane  # a menu holding a checklist, in a split of its pane
//! ```
//!
//! Exit codes follow fzf: 0 selected, 1 no input, 2 failed (logged), 130
//! cancelled.

pub mod faillog;
pub mod pane;
pub mod picker;

use std::ffi::OsString;
use std::fmt::Display;
use std::fs::File;
use std::io::{IsTerminal, Read, Write};
use std::path::PathBuf;

/// fzt's role in ordos: the name ordos starts it by.
pub const ROLE: &str = "fzt";

/// `ordos fzt ...`: `args` are what follows the role's name; the exit code.
/// fzt starts itself again (--pane's split) as this build's ordos.exe with
/// the role named, never by the name this process was started by.
pub fn run(args: Vec<OsString>) -> i32 {
    let program = match at_language::role::file() {
        Ok(file) => vec![file.to_string_lossy().into_owned(), ROLE.to_string()],
        Err(e) => {
            eprintln!("fzt: {e}");
            return 1;
        }
    };
    run_fzt(strings(args), program)
}

/// fzt as its own program, for the repo's tests and `cargo run`: `args` are
/// what follows the program's name.
pub fn main_args(args: Vec<OsString>) -> i32 {
    let program = std::env::current_exe()
        .map(|p| p.to_string_lossy().into_owned())
        .unwrap_or_else(|_| "fzt".into());
    run_fzt(strings(args), vec![program])
}

fn strings(args: Vec<OsString>) -> Vec<String> {
    args.into_iter()
        .map(|a| a.to_string_lossy().into_owned())
        .collect()
}

/// Where this fzt reads and writes: its own standard streams, or a --pane
/// split's folder, whose exit code it also writes there for the fzt that
/// opened the split.
struct Streams {
    stdin: Box<dyn Read>,
    stdin_terminal: bool,
    stdout: Box<dyn Write>,
    stderr: Box<dyn Write>,
    pane_io: Option<PathBuf>,
}

impl Streams {
    fn standard() -> Streams {
        Streams {
            stdin: Box::new(std::io::stdin()),
            stdin_terminal: std::io::stdin().is_terminal(),
            stdout: Box::new(std::io::stdout()),
            stderr: Box::new(std::io::stderr()),
            pane_io: None,
        }
    }

    /// The split's fzt reads its input from `dir` and writes its answer,
    /// errors and exit code there. The question belongs to the fzt that asked
    /// it: once that one has ended, nobody can read an answer, so the split
    /// closes and takes the folder with it.
    fn pane_io(dir: &str) -> std::io::Result<Streams> {
        let dir = PathBuf::from(dir);
        let input = File::open(dir.join(pane::PANE_IN))?;
        let out = File::create(dir.join(pane::PANE_OUT))?;
        let err = File::create(dir.join(pane::PANE_ERR))?;
        if let Ok(text) = std::fs::read_to_string(dir.join(pane::PANE_CALLER))
            && let Ok(pid) = text.parse::<u32>()
        {
            let watched = dir.clone();
            std::thread::spawn(move || {
                if pane::wait_for_process(pid).is_ok() {
                    let _ = std::fs::remove_dir_all(&watched);
                    std::process::exit(130);
                }
            });
        }
        Ok(Streams {
            stdin: Box::new(input),
            stdin_terminal: false,
            stdout: Box::new(out),
            stderr: Box::new(err),
            pane_io: Some(dir),
        })
    }

    /// Ends this fzt with `code`: under --pane-io it first records the code
    /// for the fzt that opened the split.
    fn exit(mut self, code: i32) -> i32 {
        let _ = self.stdout.flush();
        let _ = self.stderr.flush();
        if let Some(dir) = &self.pane_io {
            drop(self.stdout);
            drop(self.stderr);
            let _ = std::fs::write(dir.join(pane::PANE_CODE), code.to_string());
        }
        code
    }

    /// Ends a --pane run on exit 2. `shown` goes to whoever ran fzt and can
    /// name anything; `msg` (fixed wording) and `kv` go to the pile.
    fn fail(mut self, shown: &str, msg: &str, kv: &[(&str, &dyn Display)]) -> i32 {
        let _ = writeln!(self.stderr, "fzt: {shown}");
        let mut fields: Vec<(&str, &dyn Display)> = kv.to_vec();
        fields.push(("flags", &"pane"));
        faillog::write(msg, &fields);
        self.exit(2)
    }
}

fn run_fzt(args: Vec<String>, program: Vec<String>) -> i32 {
    faillog::crash_logged(move || {
        let mut args = args;
        let mut streams = Streams::standard();
        if let Some((dir, rest)) = pane::pane_io_arg(&args) {
            match Streams::pane_io(&dir) {
                Ok(s) => streams = s,
                Err(e) => {
                    return streams.fail(&e.to_string(), "couldn't open the --pane folder", &[]);
                }
            }
            args = rest;
        }
        if pane::has_pane(&args) {
            let mut lines = None;
            if !pane::has_yaml(&args) {
                match picker::read_lines(&mut streams.stdin, streams.stdin_terminal) {
                    Ok(l) if l.is_empty() => return streams.exit(1),
                    Ok(l) => lines = Some(l),
                    Err(e) => {
                        return streams.fail(&e, "couldn't read input", &[("error", &e)]);
                    }
                }
            }
            return match pane::run_in_pane(program, &pane::pane_args(&args), lines.as_deref()) {
                Ok(code) => streams.exit(code),
                Err(f) => streams.fail(&f.shown, f.logged, &[]),
            };
        }
        let io = picker::Io {
            stdin: std::mem::replace(&mut streams.stdin, Box::new(std::io::empty())),
            stdin_terminal: streams.stdin_terminal,
            stdout: std::mem::replace(&mut streams.stdout, Box::new(std::io::sink())),
            stderr: std::mem::replace(&mut streams.stderr, Box::new(std::io::sink())),
            screen: None,
            dir: String::new(),
        };
        let code = picker::main(&args, io);
        streams.exit(code)
    })
}
