// --pane's parts that run without a world: its arguments, the split's height, and the split's side
// (--pane-io), which reads its input from a folder and writes its answer, errors and exit code
// there. Opening a split needs the world's sessions role, so a test never asks for one.
#include "../src/internal.h"

#include <test_harness.h>

static void temp_folder(const char *name, struct buf *out) {
    struct buf base = FZTERM_BUF;
    platform_temp_dir(&base);
    struct buf leaf = FZTERM_BUF;
    buf_format(&leaf, "fzterm-pane-test-%u-%s", (unsigned)platform_process_id(), name);
    platform_path_join(out, buf_str(&base), buf_str(&leaf));
    fzterm_remove_folder(buf_str(out));
    struct error err;
    if (platform_dir_create_all(buf_str(out), &err) != status_ok) fault("%s", err.text);
    buf_drop(&leaf);
    buf_drop(&base);
}

static void put_file(str dir, const char *name, str text) {
    struct buf path = FZTERM_BUF;
    platform_path_join(&path, dir, str_from(name));
    struct error err;
    if (platform_file_write(buf_str(&path), text, &err) != status_ok) fault("%s", err.text);
    buf_drop(&path);
}

static void get_file(str dir, const char *name, struct buf *out) {
    struct buf path = FZTERM_BUF;
    platform_path_join(&path, dir, str_from(name));
    struct error err;
    if (platform_file_read(buf_str(&path), out, &err) != status_ok) buf_put(out, STR("<missing>"));
    buf_drop(&path);
}

// ---- arguments

TEST(pane_flags_are_pane_with_or_without_a_value) {
    EXPECT_EQ(fzterm_is_pane_flag(STR("--pane")), true);
    EXPECT_EQ(fzterm_is_pane_flag(STR("-pane")), true);
    EXPECT_EQ(fzterm_is_pane_flag(STR("--pane=true")), true);
    EXPECT_EQ(fzterm_is_pane_flag(STR("--pane-io")), false);
    EXPECT_EQ(fzterm_is_pane_flag(STR("--panes")), false);
    EXPECT_EQ(fzterm_is_pane_flag(STR("pane")), false);
}

TEST(has_pane_stops_at_the_double_dash_and_honours_false) {
    str on[] = {STR("--border"), STR("--pane")};
    EXPECT_EQ(fzterm_has_pane(on, 2), true);
    str off[] = {STR("--pane=false")};
    EXPECT_EQ(fzterm_has_pane(off, 1), false);
    str after[] = {STR("--border"), STR("--"), STR("--pane")};
    EXPECT_EQ(fzterm_has_pane(after, 3), false);
}

TEST(has_yaml_finds_each_spelling) {
    str a[] = {STR("--yaml"), STR("m.yaml")};
    EXPECT_EQ(fzterm_has_yaml(a, 2), true);
    str b[] = {STR("-yaml=m.yaml")};
    EXPECT_EQ(fzterm_has_yaml(b, 1), true);
    str c[] = {STR("--yamlish")};
    EXPECT_EQ(fzterm_has_yaml(c, 1), false);
    str d[] = {STR("--"), STR("--yaml")};
    EXPECT_EQ(fzterm_has_yaml(d, 2), false);
}

TEST(the_split_s_flags_drop_pane_and_what_follows_the_double_dash) {
    str args[] = {STR("--border"), STR("--pane"), STR("--title"), STR("t"), STR("-pane=true"), STR("--"), STR("x")};
    str *out;
    size_t n;
    fzterm_pane_args(args, 7, &out, &n);
    CHECK_EQ(n, (size_t)3);
    EXPECT_STR_EQ(out[0], STR("--border"));
    EXPECT_STR_EQ(out[1], STR("--title"));
    EXPECT_STR_EQ(out[2], STR("t"));
    fzterm_args_drop(out, n);
}

TEST(pane_io_takes_its_folder_in_either_form) {
    str spaced[] = {STR("--filter"), STR("a"), STR("--pane-io"), STR("C:\\x"), STR("--border")};
    str dir;
    str *rest;
    size_t n;
    CHECK_EQ(fzterm_pane_io_arg(spaced, 5, &dir, &rest, &n), true);
    EXPECT_STR_EQ(dir, STR("C:\\x"));
    CHECK_EQ(n, (size_t)3);
    EXPECT_STR_EQ(rest[0], STR("--filter"));
    EXPECT_STR_EQ(rest[1], STR("a"));
    EXPECT_STR_EQ(rest[2], STR("--border"));
    fzterm_args_drop(rest, n);
    str joined[] = {STR("-pane-io=D:\\y"), STR("--border")};
    CHECK_EQ(fzterm_pane_io_arg(joined, 2, &dir, &rest, &n), true);
    EXPECT_STR_EQ(dir, STR("D:\\y"));
    CHECK_EQ(n, (size_t)1);
    EXPECT_STR_EQ(rest[0], STR("--border"));
    fzterm_args_drop(rest, n);
    str none[] = {STR("--"), STR("--pane-io"), STR("z")};
    EXPECT_EQ(fzterm_pane_io_arg(none, 3, &dir, &rest, &n), false);
    str last[] = {STR("--pane-io")};
    EXPECT_EQ(fzterm_pane_io_arg(last, 1, &dir, &rest, &n), false);
}

TEST(the_split_fits_the_list_within_half_the_pane) {
    EXPECT_EQ(fzterm_pane_height(0, 3), (int64_t)10);
    EXPECT_EQ(fzterm_pane_height(0, 0), (int64_t)8);
    EXPECT_EQ(fzterm_pane_height(50, 3), (int64_t)10);
    EXPECT_EQ(fzterm_pane_height(50, 100), (int64_t)25);
    EXPECT_EQ(fzterm_pane_height(10, 100), (int64_t)8);
}

// ---- the split's side

TEST(the_split_answers_through_its_folder) {
    struct buf dir = FZTERM_BUF;
    temp_folder("answer", &dir);
    struct buf log = FZTERM_BUF;
    platform_path_join(&log, buf_str(&dir), STR("fzt.log"));
    fzterm_log_use(buf_str(&log));
    put_file(buf_str(&dir), FZTERM_PANE_IN, STR("grape\napple pie\nbanana\n"));
    str args[] = {STR("--pane-io"), buf_str(&dir), STR("--filter"), STR("ap")};
    EXPECT_EQ(fzterm_main_args(args, 4), 0);
    struct buf got = FZTERM_BUF;
    get_file(buf_str(&dir), FZTERM_PANE_OUT, &got);
    EXPECT_STR_EQ(buf_str(&got), STR("apple pie\ngrape\n"));
    buf_clear(&got);
    get_file(buf_str(&dir), FZTERM_PANE_ERR, &got);
    EXPECT_STR_EQ(buf_str(&got), STR(""));
    buf_clear(&got);
    get_file(buf_str(&dir), FZTERM_PANE_CODE, &got);
    EXPECT_STR_EQ(buf_str(&got), STR("0"));
    buf_drop(&got);
    fzterm_log_close();
    fzterm_remove_folder(buf_str(&dir));
    buf_drop(&log);
    buf_drop(&dir);
}

// A caller file is left out: the split would watch this test's own process, and platform's watch
// is a thread that lasts until that process ends (fzt's split ends right after it answers).
TEST(the_split_records_a_failure) {
    struct buf dir = FZTERM_BUF;
    temp_folder("failure", &dir);
    struct buf log = FZTERM_BUF;
    platform_path_join(&log, buf_str(&dir), STR("fzt.log"));
    fzterm_log_use(buf_str(&log));
    put_file(buf_str(&dir), FZTERM_PANE_IN, STR(""));
    str args[] = {STR("--pane-io"), buf_str(&dir), STR("--bogus")};
    EXPECT_EQ(fzterm_main_args(args, 3), 2);
    struct buf got = FZTERM_BUF;
    get_file(buf_str(&dir), FZTERM_PANE_ERR, &got);
    EXPECT_CONTAINS(buf_str(&got), "flag provided but not defined: -bogus\n");
    buf_clear(&got);
    get_file(buf_str(&dir), FZTERM_PANE_CODE, &got);
    EXPECT_STR_EQ(buf_str(&got), STR("2"));
    buf_clear(&got);
    fzterm_log_close();
    get_file(buf_str(&dir), "fzt.log", &got);
    EXPECT_CONTAINS(buf_str(&got), " error bad flag ");
    buf_drop(&got);
    fzterm_remove_folder(buf_str(&dir));
    buf_drop(&log);
    buf_drop(&dir);
}

TEST(a_split_without_its_folder_fails_with_exit_2) {
    struct buf dir = FZTERM_BUF;
    temp_folder("gone", &dir);
    struct buf log = FZTERM_BUF;
    platform_path_join(&log, buf_str(&dir), STR("fzt.log"));
    fzterm_log_use(buf_str(&log));
    struct buf missing = FZTERM_BUF;
    platform_path_join(&missing, buf_str(&dir), STR("missing"));
    str args[] = {STR("--pane-io"), buf_str(&missing), STR("--filter"), STR("a")};
    EXPECT_EQ(fzterm_main_args(args, 4), 2);
    fzterm_log_close();
    struct buf got = FZTERM_BUF;
    get_file(buf_str(&dir), "fzt.log", &got);
    EXPECT_CONTAINS(buf_str(&got), " error couldn't open the --pane folder flags=pane ");
    EXPECT_NOT_CONTAINS(buf_str(&got), "missing");
    buf_drop(&got);
    fzterm_remove_folder(buf_str(&dir));
    buf_drop(&missing);
    buf_drop(&log);
    buf_drop(&dir);
}

// ---- fztbench

TEST(the_bench_runs_a_small_menu) {
    str args[] = {STR("-entries"), STR("5"), STR("-runs"), STR("2"), STR("-keys"), STR("it")};
    EXPECT_EQ(fzterm_bench_main(args, 6), 0);
}
