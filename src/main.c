// fzt as its own program, for this repo's tests; in the world it is the fzt role (fzterm_run).
// Its first word fztbench runs the in-process timings instead (the Rust's second binary: the builder
// builds one program).
#include "internal.h"

int main(int argc, char **argv) {
    size_t count = argc > 1 ? (size_t)argc - 1 : 0;
    str *args = ALLOC(alloc_heap(), str, count > 0 ? count : 1);
    for (size_t i = 0; i < count; i++) args[i] = str_from(argv[i + 1]);
    int code;
    if (count > 0 && str_eq(args[0], STR("fztbench"))) code = fzterm_bench_main(&args[1], count - 1);
    else code = fzterm_main_args(args, count);
    fzterm_log_close();
    ALLOC_DROP(alloc_heap(), args, count > 0 ? count : 1);
    return code;
}
