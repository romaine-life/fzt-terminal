//! fzt's command-line picker (Go: the picker package): its flags, the rows
//! it reads from standard input or a YAML menu, and the pick it writes back.
//! Shell scripts pipe a list in and read the selection back:
//!
//! ```text
//! $entries | fzt --layout reverse --border --header "Remove which repo?"
//! fzt --yaml menu.yaml --title "What would you like to do?"
//! ls | fzt --filter "query"          # non-interactive: ranked matches
//! $rows | fzt --input-col 3          # rows with a 3rd field ask for text
//! ```
//!
//! The `fzt` role runs it in the terminal it was started in; fzt-automate's
//! resident runs it on a screen the sessions role draws ([`Io::screen`]).
//!
//! Exit codes follow fzf: 0 selected, 1 no input, 2 failed (logged), 130
//! cancelled.

use std::cell::RefCell;
use std::fmt::Display;
use std::io::{BufRead, BufReader, Read, Write};
use std::path::Path;
use std::rc::Rc;

use fzt::column::parse_lines;
use fzt::input::format_output;
use fzt::scorer::score_item;
use fzt::state::{Config, Item, ItemAction, ancestor_names};
use fzt::terminal::Served;
use goflag::{ErrorHandling, FlagSet};

use crate::faillog;

/// Where a picker reads its rows, writes its pick and its errors, and draws.
pub struct Io {
    pub stdin: Box<dyn Read>,
    /// Standard input is a terminal: there is no list piped in.
    pub stdin_terminal: bool,
    pub stdout: Box<dyn Write>,
    pub stderr: Box<dyn Write>,
    /// The terminal to draw on; None is the one this process runs in.
    pub screen: Option<Served>,
    /// The folder a row's relative path is read from (a folder gets its
    /// icon); empty is this process's.
    pub dir: String,
}

/// A writer shared by the flags' messages and the picker's own.
#[derive(Clone)]
struct Shared(Rc<RefCell<Box<dyn Write>>>);

impl Write for Shared {
    fn write(&mut self, buf: &[u8]) -> std::io::Result<usize> {
        self.0.borrow_mut().write(buf)
    }
    fn flush(&mut self) -> std::io::Result<()> {
        self.0.borrow_mut().flush()
    }
}

/// One picker's flags that were set and its error writer, for its failures
/// to name.
struct Run {
    set: Vec<String>,
    stderr: Shared,
}

impl Run {
    /// Returns exit 2. `shown` goes to whoever ran fzt and can name anything;
    /// `msg` (fixed wording) and `kv` go to the pile, so they hold no path,
    /// item or text from the caller.
    fn fail(&mut self, shown: &str, msg: &str, kv: &[(&str, &dyn Display)]) -> i32 {
        let _ = writeln!(self.stderr, "fzt: {shown}");
        self.log_failure(msg, kv);
        2
    }

    /// Adds the flags that were set, without their values: fzt runs inside
    /// other tools, and those names are what say which one called it.
    fn log_failure(&self, msg: &str, kv: &[(&str, &dyn Display)]) {
        let flags = self.set.join(",");
        let mut fields: Vec<(&str, &dyn Display)> = kv.to_vec();
        fields.push(("flags", &flags));
        faillog::write(msg, &fields);
    }
}

/// A parse error kept only when it holds nothing but a flag's name.
fn flag_error(text: &str) -> String {
    for prefix in [
        "flag provided but not defined: -",
        "flag needs an argument: -",
    ] {
        if let Some(name) = text.strip_prefix(prefix)
            && !name.is_empty()
            && name
                .bytes()
                .all(|b| b.is_ascii_lowercase() || b.is_ascii_digit() || b == b'-')
        {
            return text.to_string();
        }
    }
    "a flag has a bad value".into()
}

/// Runs the picker with `args` (fzt's flags) and returns its exit code.
pub fn main(args: &[String], mut io: Io) -> i32 {
    let stderr = Shared(Rc::new(RefCell::new(std::mem::replace(
        &mut io.stderr,
        Box::new(std::io::sink()),
    ))));
    let mut flags = FlagSet::new("fzt", ErrorHandling::ContinueOnError);
    flags.set_output(Some(Box::new(stderr.clone())));
    let layout = flags.string(
        "layout",
        "default",
        "Layout: 'default' (prompt at bottom) or 'reverse' (prompt at top)",
    );
    let border = flags.bool("border", false, "Draw border around the finder");
    let header_lines = flags.int(
        "header-lines",
        0,
        "Number of leading input lines pinned as a header (not filtered)",
    );
    let header = flags.string(
        "header",
        "",
        "Header line (delimiter-separated for columns)",
    );
    let nth = flags.string(
        "nth",
        "",
        "Comma-separated field indices to search (1-based)",
    );
    let accept_nth = flags.string(
        "accept-nth",
        "",
        "Comma-separated field indices to output (1-based)",
    );
    let _prompt = flags.string("prompt", "> ", "Prompt string");
    let delimiter = flags.string("delimiter", "\t", "Field delimiter");
    let tiered = flags.bool(
        "tiered",
        false,
        "Input is a tree: the first column is depth, and a row holds the deeper rows after it (Enter opens it, Esc or Backspace goes back)",
    );
    let depth_penalty = flags.int(
        "depth-penalty",
        5,
        "Score penalty per depth level (with --tiered)",
    );
    let search_cols = flags.string(
        "search-cols",
        "",
        "Comma-separated field indices qualifying for the name tier (overrides --nth)",
    );
    let search_depth = flags.int(
        "search-depth",
        0,
        "Limit search to N levels below the current scope (0 = unlimited)",
    );
    let filter = flags.string(
        "filter",
        "",
        "Non-interactive: print matches for this query, best first, and exit",
    );
    let show_scores = flags.bool("show-scores", false, "Annotate --filter output with scores");
    let ansi = flags.bool(
        "ansi",
        false,
        "Parse and preserve ANSI color codes from input",
    );
    let yaml_path = flags.string(
        "yaml",
        "",
        "Load a hierarchical tree from a YAML file (implies tree mode)",
    );
    let title = flags.string("title", "", "Title shown on the border");
    let title_pos = flags.string(
        "title-pos",
        "left",
        "Title position: 'left', 'center' or 'right'",
    );
    let tags_col = flags.int(
        "tags-col",
        0,
        "Field index (1-based) holding a row's tags, separated by spaces or commas, for tag search (the : palette's tags toggle)",
    );
    let input_col = flags.int(
        "input-col",
        0,
        "Field index (1-based) that makes a row ask for text: a row with this field set prompts for text on Enter, the field as its hint, and prints the selection, a tab and the text",
    );
    let checklist_col = flags.int(
        "checklist-col",
        0,
        "Field index (1-based) that makes a folder a checklist (with --tiered): when set, Enter or a click on one of its rows ticks it, and a pick elsewhere prints the pick and then each ticked row, a line each",
    );
    let ticked_col = flags.int(
        "ticked-col",
        0,
        "Field index (1-based) that ticks a checklist's row as the menu opens when it is set",
    );
    let version = flags.bool("version", false, "Print version and exit");
    flags.string_var(&delimiter, "d", "\t", "Field delimiter (shorthand)");
    // Accepted for fzf compatibility; the picker always takes the full screen.
    let _height = flags.string("height", "", "Ignored (fzf compatibility)");
    let _ = &layout;

    let parsed = flags.parse(args.iter().cloned());
    let mut set = Vec::new();
    flags.visit(|f| set.push(f.name.clone()));
    let mut r = Run {
        set,
        stderr: stderr.clone(),
    };
    if let Err(e) = parsed {
        if e.is_help() {
            return 0;
        }
        let text = match &e {
            goflag::Error::Failed(t) => t.clone(),
            goflag::Error::Help => String::new(),
        };
        // flag has already told stderr.
        let why = flag_error(&text);
        r.log_failure("bad flag", &[("error", &why)]);
        return 2;
    }

    if version.get() {
        let _ = writeln!(io.stdout, "{}", buildinfo::version());
        return 0;
    }

    let delimiter = delimiter.get();
    let mut cfg = Config {
        border: border.get(),
        header_lines: header_lines.get().max(0) as usize,
        nth: parse_int_list(&nth.get()),
        accept_nth: parse_int_list(&accept_nth.get()),
        tiered: tiered.get(),
        depth_penalty: depth_penalty.get() as isize,
        search_cols: parse_int_list(&search_cols.get()),
        search_depth: search_depth.get() as isize,
        title: title.get(),
        title_pos: title_pos.get(),
        // A plain picker has no commands to offer; keep the `:` palette out.
        hide_palette: true,
        env_tags: vec!["terminal".into()],
        ..Default::default()
    };

    let yaml_path = yaml_path.get();
    let items: Vec<Item> = if !yaml_path.is_empty() {
        let mut path = yaml_path.clone();
        if !io.dir.is_empty() && !Path::new(&path).is_absolute() {
            path = Path::new(&io.dir)
                .join(&path)
                .to_string_lossy()
                .into_owned();
        }
        let loaded = std::fs::read_to_string(&path)
            .map_err(|e| (format!("open {path}: {}", os_cause(&e)), os_cause(&e)))
            .and_then(|text| {
                fzt::yaml::load_yaml_from_str(&text)
                    .map_err(|e| (format!("parsing {path}: {e}"), "not a valid menu".into()))
            });
        let mut loaded = match loaded {
            Ok(items) => items,
            Err((shown, cause)) => {
                return r.fail(
                    &format!("loading yaml: loading {path}: {shown}"),
                    "couldn't load --yaml",
                    &[("error", &cause)],
                );
            }
        };
        cfg.tiered = true;
        let header = header.get();
        if !header.is_empty() {
            let header_item = Item {
                fields: header.split(delimiter.as_str()).map(String::from).collect(),
                depth: -1,
                ..Default::default()
            };
            loaded.insert(0, header_item);
            if cfg.header_lines == 0 {
                cfg.header_lines = 1;
            }
        }
        loaded
    } else {
        let lines = match read_lines(&mut io.stdin, io.stdin_terminal) {
            Ok(l) => l,
            Err(e) => return r.fail(&e, "couldn't read input", &[("error", &e)]),
        };
        if lines.is_empty() {
            return 1;
        }
        stdin_items(
            &lines,
            &mut cfg,
            &delimiter,
            ansi.get(),
            &header.get(),
            Columns {
                input: input_col.get(),
                tags: tags_col.get(),
                checklist: checklist_col.get(),
                ticked: ticked_col.get(),
            },
            &io.dir,
        )
    };

    let filter = filter.get();
    if !filter.is_empty() {
        let data = if cfg.header_lines > 0 && cfg.header_lines <= items.len() {
            &items[cfg.header_lines..]
        } else {
            &items[..]
        };
        filter_to(&mut io.stdout, data, &filter, &cfg, show_scores.get());
        return 0;
    }

    let picked = match io.screen.take() {
        Some(screen) => fzt::terminal::run_on(screen, items, cfg, fzt::host::ENGINE_VERSION),
        None => fzt::terminal::run(items, cfg, fzt::host::ENGINE_VERSION),
    };
    let pick = match picked {
        Ok(p) => p,
        Err(e) => {
            let e = e.to_string();
            return r.fail(&e, "couldn't open the terminal", &[("error", &e)]);
        }
    };
    if pick.kind == "cancel" {
        return 130;
    }
    if let Err(e) = writeln!(io.stdout, "{}", pick.output) {
        let e = e.to_string();
        return r.fail(&e, "couldn't write the result", &[("error", &e)]);
    }
    0
}

/// Why a file wouldn't load, without its path: the system's own words.
fn os_cause(e: &std::io::Error) -> String {
    let text = e.to_string();
    match text.find(" (os error") {
        Some(i) => text[..i].to_string(),
        None => text,
    }
}

/// The rows piped in, without blank lines. A terminal is no input.
pub fn read_lines(input: &mut dyn Read, terminal: bool) -> Result<Vec<String>, String> {
    if terminal {
        return Err("no input: pipe a list in or pass --yaml".into());
    }
    let mut lines = Vec::new();
    let mut reader = BufReader::new(input);
    let mut buf = Vec::new();
    loop {
        buf.clear();
        let n = reader
            .read_until(b'\n', &mut buf)
            .map_err(|e| e.to_string())?;
        if n == 0 {
            break;
        }
        if buf.last() == Some(&b'\n') {
            buf.pop();
        }
        if buf.len() > 1024 * 1024 {
            return Err("bufio.Scanner: token too long".into());
        }
        let line = String::from_utf8_lossy(&buf);
        let line = line.trim_end_matches('\r');
        if !line.is_empty() {
            lines.push(line.to_string());
        }
    }
    Ok(lines)
}

/// Whether a line names a directory, relative to `dir` (this process's when
/// empty). Surrounding quotes are stripped: PowerShell quotes completions
/// that contain spaces ('.\My Folder').
fn is_dir(s: &str, dir: &str) -> bool {
    let mut s = s.trim_matches(fzt::gostr::is_space);
    let b = s.as_bytes();
    if b.len() >= 2 && (b[0] == b'\'' || b[0] == b'"') && b[b.len() - 1] == b[0] {
        s = &s[1..s.len() - 1];
    }
    if s.is_empty() {
        return false;
    }
    let path = if !dir.is_empty() && !Path::new(s).is_absolute() {
        Path::new(dir).join(s)
    } else {
        Path::new(s).to_path_buf()
    };
    std::fs::metadata(path).is_ok_and(|m| m.is_dir())
}

fn parse_int_list(s: &str) -> Vec<isize> {
    if s.is_empty() {
        return Vec::new();
    }
    s.split(',')
        .filter_map(|p| p.trim_matches(fzt::gostr::is_space).parse::<isize>().ok())
        .collect()
}

/// The 1-based fields that carry a row's settings (0: none).
struct Columns {
    input: i64,
    tags: i64,
    checklist: i64,
    ticked: i64,
}

/// Whether a row's `col`-th field (1-based) is set.
fn set(item: &Item, col: i64) -> bool {
    col > 0 && item.fields.len() as i64 >= col && !item.fields[(col - 1) as usize].is_empty()
}

/// Depth-prefixed rows linked as a tree, as a YAML menu is: a row's parent
/// is the nearest earlier row one level shallower.
fn link_tree(rows: &mut [Item]) {
    let mut stack: Vec<usize> = Vec::new();
    for i in 0..rows.len() {
        while let Some(&top) = stack.last() {
            if rows[top].depth >= rows[i].depth {
                stack.pop();
            } else {
                break;
            }
        }
        rows[i].parent_idx = -1;
        rows[i].path = rows[i].fields[0].clone();
        if let Some(&p) = stack.last() {
            rows[i].parent_idx = p as isize;
            rows[i].path = format!("{} › {}", rows[p].path, rows[i].fields[0]);
            rows[p].children.push(i);
            rows[p].has_children = true;
        }
        stack.push(i);
    }
}

/// The picker's items from piped lines: the header first, then the rows,
/// linked into a tree when `cfg.tiered` is set.
fn stdin_items(
    lines: &[String],
    cfg: &mut Config,
    delimiter: &str,
    ansi: bool,
    header: &str,
    cols: Columns,
    dir: &str,
) -> Vec<Item> {
    let tiered = cfg.tiered;
    let mut lines = lines.to_vec();
    if !header.is_empty() {
        // The header has no depth column of its own.
        let h = if tiered {
            format!("0{delimiter}{header}")
        } else {
            header.to_string()
        };
        lines.insert(0, h);
        if cfg.header_lines == 0 {
            cfg.header_lines = 1;
        }
    }
    let mut items = parse_lines(&lines, delimiter, tiered, ansi);
    // Lists draw with the menu's tree renderer, so every fzt picker looks the same.
    cfg.tiered = true;
    let start = cfg.header_lines.min(items.len());
    if !header.is_empty() {
        items[0].depth = -1;
    }
    if tiered {
        // The state sets header lines apart, so a parent index counts from the
        // first row after them.
        link_tree(&mut items[start..]);
    }
    for item in &mut items[start..] {
        item.is_dir = is_dir(&item.fields[0], dir);
        if cols.tags >= 1 && item.fields.len() as i64 >= cols.tags {
            let tags = fzt::edit::parse_tags(&item.fields[(cols.tags - 1) as usize]);
            item.tags = (!tags.is_empty()).then_some(tags);
        }
        item.checklist = item.has_children && set(item, cols.checklist);
        item.ticked = set(item, cols.ticked);
        if !item.has_children && set(item, cols.input) {
            item.action = Some(ItemAction {
                kind: "input".into(),
                target: item.fields[(cols.input - 1) as usize].clone(),
            });
        }
    }
    items
}

/// The non-interactive ranking (Go: tui.FilterTo): every item matching
/// `query`, best first, as fzt prints a pick.
pub fn filter_to(w: &mut dyn Write, items: &[Item], query: &str, cfg: &Config, show_scores: bool) {
    let search_cols = if cfg.search_cols.is_empty() {
        &cfg.nth
    } else {
        &cfg.search_cols
    };
    let mut matched = Vec::new();
    for item in items {
        let ancestors = ancestor_names(items, item);
        if let Some((mut ts, _)) = score_item(&item.fields, query, search_cols, &ancestors) {
            if cfg.tiered {
                ts.name -= item.depth as i64 * cfg.depth_penalty as i64;
            }
            matched.push((ts, item));
        }
    }
    matched.sort_by(|a, b| {
        if b.0.less(&a.0) {
            std::cmp::Ordering::Less
        } else if a.0.less(&b.0) {
            std::cmp::Ordering::Greater
        } else {
            std::cmp::Ordering::Equal
        }
    });
    for (ts, item) in matched {
        let out = format_output(item, cfg);
        let _ = if show_scores {
            writeln!(
                w,
                "[score=N:{} D:{} A:{}] {out}",
                ts.name, ts.desc, ts.ancestor
            )
        } else {
            writeln!(w, "{out}")
        };
    }
}
