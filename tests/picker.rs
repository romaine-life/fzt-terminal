//! The Go fzt's picker, recorded by testdata/compare (fzt-terminal v0.1.249,
//! its last Go release) into tests/data/picker.json, replayed through
//! `fzt_terminal::picker::main`: the same rows, flags and keys must print
//! the same, say the same on stderr and exit the same. Interactive cases
//! run on a served terminal, their keys sent as a terminal sends them.

use std::cell::RefCell;
use std::io::Write;
use std::path::Path;
use std::rc::Rc;

use fzt_terminal::picker::{Io, main};
use serde::Deserialize;

#[derive(Deserialize)]
struct File {
    cases: Vec<Case>,
}

#[derive(Deserialize)]
struct Case {
    name: String,
    args: Option<Vec<String>>,
    stdin: String,
    #[serde(default)]
    keys: Option<Vec<String>>,
    stdout: String,
    stderr: String,
    code: i32,
}

#[derive(Clone, Default)]
struct Captured(Rc<RefCell<Vec<u8>>>);

impl Write for Captured {
    fn write(&mut self, buf: &[u8]) -> std::io::Result<usize> {
        self.0.borrow_mut().extend_from_slice(buf);
        Ok(buf.len())
    }
    fn flush(&mut self) -> std::io::Result<()> {
        Ok(())
    }
}

impl Captured {
    fn text(&self) -> String {
        String::from_utf8_lossy(&self.0.borrow()).into_owned()
    }
}

fn key_bytes(step: &str) -> Vec<u8> {
    let (kind, arg) = step.split_once(':').unwrap();
    if kind == "t" {
        return arg.as_bytes().to_vec();
    }
    match arg {
        "enter" => b"\r".to_vec(),
        "esc" => b"\x1b[27u".to_vec(),
        "down" => b"\x1b[B".to_vec(),
        "up" => b"\x1b[A".to_vec(),
        "right" => b"\x1b[C".to_vec(),
        "left" => b"\x1b[D".to_vec(),
        "ctrl-c" => b"\x03".to_vec(),
        "bs" => b"\x7f".to_vec(),
        other => panic!("no key {other}"),
    }
}

const MENU: &str = "- name: lights
  description: the house's lights
  children:
    - name: on
      action: lights on
    - name: off
      action: lights off
- name: repos
  url: https://forgejo.romaine.life
- name: shell
  action: pwsh
";

#[test]
fn the_picker_answers_as_the_go_one() {
    let dir = std::env::temp_dir().join(format!("fzt-picker-cases-{}", std::process::id()));
    let _ = std::fs::remove_dir_all(&dir);
    std::fs::create_dir_all(dir.join("sub")).unwrap();
    std::fs::write(dir.join("menu.yaml"), MENU).unwrap();
    std::fs::write(dir.join("bad.yaml"), "- name: [unclosed\n").unwrap();
    std::fs::write(dir.join("file.txt"), "").unwrap();
    // SAFETY: the test sets it before any thread reads it.
    unsafe { std::env::set_var("FZT_LOG", dir.join("fzt.log")) };
    let dir_text = dir.to_string_lossy().into_owned();

    let path = Path::new(env!("CARGO_MANIFEST_DIR")).join("tests/data/picker.json");
    let file: File = serde_json::from_str(&std::fs::read_to_string(path).unwrap()).unwrap();
    let mut failed = Vec::new();
    for case in &file.cases {
        let (stdout, stderr) = (Captured::default(), Captured::default());
        let mut io = Io {
            stdin: Box::new(std::io::Cursor::new(case.stdin.clone().into_bytes())),
            stdin_terminal: false,
            stdout: Box::new(stdout.clone()),
            stderr: Box::new(stderr.clone()),
            screen: None,
            dir: dir_text.clone(),
        };
        if let Some(keys) = &case.keys {
            let (screen, input) = fzt::terminal::served(80, 24, Box::new(std::io::sink()));
            for k in keys {
                input.input(&key_bytes(k));
            }
            io.screen = Some(screen);
        }
        let code = main(case.args.as_deref().unwrap_or_default(), io);
        let err = stderr.text().replace(&dir_text, "<dir>");
        // A YAML parser's own account of a bad file is its own; the rest is the picker's.
        let err_same = if case.name == "bad yaml" {
            let cut = |s: &str| {
                s.split("bad.yaml: ")
                    .take(2)
                    .collect::<Vec<_>>()
                    .join("bad.yaml: ")
            };
            cut(&err) == cut(&case.stderr)
        } else {
            err == case.stderr
        };
        if code != case.code || stdout.text() != case.stdout || !err_same {
            failed.push(format!(
                "{} {:?}\n  code {} want {}\n  stdout {:?}\n  want   {:?}\n  stderr {:?}\n  want   {:?}",
                case.name,
                case.args,
                code,
                case.code,
                stdout.text(),
                case.stdout,
                err,
                case.stderr
            ));
        }
    }
    let _ = std::fs::remove_dir_all(&dir);
    assert!(
        failed.is_empty(),
        "{} of {} differ:\n{}",
        failed.len(),
        file.cases.len(),
        failed.join("\n")
    );
    eprintln!("{} picker cases identical", file.cases.len());
}
