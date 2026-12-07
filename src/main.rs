//! `fzt` as its own program, for the repo's tests and `cargo run`; in the
//! world it is ix's fzt role (`fzt_terminal::run`).

fn main() {
    std::process::exit(fzt_terminal::main_args(
        std::env::args_os().skip(1).collect(),
    ))
}
