//! fztbench times an fzt menu in process: fzt's engine already running, as
//! the resident fzt-automate holds it. Opening a menu and each key are calls
//! into it, timed around the call (FT-18, for FT-17's resident-helper
//! design).
//!
//! Its other half, timing a fresh fzt in a new pane, is gone with the world
//! (ATT-55): it is to be written again as a world test, timing a menu to the
//! cells the window holds.
//!
//! It prints every sample as it is taken, then each measurement's median,
//! fastest and slowest. It passes or fails nothing: timings vary with the
//! machine's load, so a threshold would be a flaky test.

use std::time::Instant;

use fzt::host::{KeyEvent, Options, Session};

fn main() {
    let mut flags = goflag::FlagSet::command_line();
    let entries = flags.int("entries", 300, "entries in the menu");
    let runs = flags.int("runs", 10, "samples of each measurement");
    let keys = flags.string(
        "keys",
        "item 1",
        "keys typed after opening, one sample each",
    );
    let _ = flags.parse_os_args();
    if let Err(e) = run(entries.get(), runs.get(), &keys.get()) {
        eprintln!("fztbench: {e}");
        std::process::exit(1);
    }
}

fn menu_yaml(entries: i64) -> String {
    (0..entries.max(0))
        .map(|i| {
            format!(
                "- name: fztbench-{i:03} item {i}\n  description: entry {i} of the bench menu\n"
            )
        })
        .collect()
}

struct Series {
    name: &'static str,
    samples: Vec<f64>,
}

impl Series {
    fn add(&mut self, v: f64) {
        self.samples.push(v);
        println!("  {:<44} {v:8.2} ms", self.name);
    }

    fn summary(&self) -> String {
        if self.samples.is_empty() {
            return format!("  {:<44} no samples", self.name);
        }
        let mut v = self.samples.clone();
        v.sort_by(f64::total_cmp);
        format!(
            "  {:<44} {:8.2} {:8.2} {:8.2}",
            self.name,
            v[v.len() / 2],
            v[0],
            v[v.len() - 1]
        )
    }
}

fn ms(from: Instant) -> f64 {
    from.elapsed().as_secs_f64() * 1000.0
}

fn run(entries: i64, runs: i64, keys: &str) -> Result<(), String> {
    let menu = menu_yaml(entries);
    let v = match buildinfo::tag() {
        "" => "local build",
        t => t,
    };
    println!("fztbench {v}: {entries} entries, {runs} runs\n");
    let in_proc = in_process(&menu, runs, keys).map_err(|e| format!("in process: {e}"))?;
    println!("\nsummary (ms: median, fastest, slowest)");
    for s in &in_proc {
        println!("{}", s.summary());
    }
    Ok(())
}

/// fzt's engine already in this process, as a running program holds it:
/// opening a menu to its first frame, and each key to the next frame.
fn in_process(menu: &str, runs: i64, keys: &str) -> Result<Vec<Series>, String> {
    println!("in process: fzt's engine linked into fztbench");
    let mut open = Series {
        name: "in process: open menu, first frame",
        samples: Vec::new(),
    };
    let mut key = Series {
        name: "in process: key, next frame",
        samples: Vec::new(),
    };
    let opts = Options {
        title: "fztbench".into(),
        width: 120,
        height: 40,
        ..Default::default()
    };
    for _ in 0..runs {
        let a = Instant::now();
        // Opening answers with the first frame.
        let (mut s, _) = Session::open(menu, &opts).map_err(|e| e.to_string())?;
        open.add(ms(a));
        for c in keys.chars() {
            let a = Instant::now();
            s.key(&KeyEvent::char(c))
                .map_err(|e| format!("key {c:?}: {e}"))?;
            key.add(ms(a));
        }
    }
    Ok(vec![open, key])
}
