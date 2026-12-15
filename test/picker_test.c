// The picker without a terminal: its flags and their errors as Go's flag package wrote them, the
// rows read from a pipe, the rows' settings and tree, --yaml, --filter's ranking, and the failure
// log's lines. New with the port (the Rust had no tests), so the sanitizers and the allocator's
// leak list have the picker to run over.
#include "../src/internal.h"

#include <test_harness.h>
#include <string.h>

// ---- helpers

// A throwaway folder of the test's own, its path in out.
static void temp_folder(const char *name, struct buf *out) {
    struct buf base = FZTERM_BUF;
    platform_temp_dir(&base);
    struct buf leaf = FZTERM_BUF;
    buf_format(&leaf, "fzterm-test-%u-%s", (unsigned)platform_process_id(), name);
    platform_path_join(out, buf_str(&base), buf_str(&leaf));
    fzterm_remove_folder(buf_str(out));
    struct error err;
    if (platform_dir_create_all(buf_str(out), &err) != status_ok) fault("%s", err.text);
    buf_drop(&leaf);
    buf_drop(&base);
}

// A run of the picker over input (or a terminal, with no input), its log in a throwaway file.
struct ran {
    int code;
    struct buf out;
    struct buf errout;
    struct buf log;
};

static struct ran run_picker(const str *args, size_t count, const char *input, str dir) {
    struct buf folder = FZTERM_BUF;
    temp_folder("log", &folder);
    struct buf log = FZTERM_BUF;
    platform_path_join(&log, buf_str(&folder), STR("fzt.log"));
    fzterm_log_use(buf_str(&log));
    struct ran r = {.out = FZTERM_BUF, .errout = FZTERM_BUF, .log = FZTERM_BUF};
    struct fzterm_text_reader text = {input != nullptr ? str_from(input) : STR(""), 0};
    struct fzterm_io io = {
        .in = fzterm_text_reader(&text),
        .in_terminal = input == nullptr,
        .out = &r.out,
        .errout = &r.errout,
        .dir = dir,
    };
    r.code = fzterm_picker_main(args, count, &io);
    fzterm_log_close();
    struct error err;
    (void)platform_file_read(buf_str(&log), &r.log, &err);
    fzterm_remove_folder(buf_str(&folder));
    buf_drop(&log);
    buf_drop(&folder);
    return r;
}

static void ran_drop(struct ran *r) {
    buf_drop(&r->out);
    buf_drop(&r->errout);
    buf_drop(&r->log);
}

// ---- flags

TEST(a_flag_error_keeps_only_a_flag_s_name) {
    EXPECT_STR_EQ(fzterm_flag_error(STR("flag provided but not defined: -bogus")),
                  STR("flag provided but not defined: -bogus"));
    EXPECT_STR_EQ(fzterm_flag_error(STR("flag needs an argument: -title-pos")),
                  STR("flag needs an argument: -title-pos"));
    EXPECT_STR_EQ(fzterm_flag_error(STR("flag provided but not defined: -C:\\secret")), STR("a flag has a bad value"));
    EXPECT_STR_EQ(fzterm_flag_error(STR("flag provided but not defined: -")), STR("a flag has a bad value"));
    EXPECT_STR_EQ(fzterm_flag_error(STR("invalid value \"x\" for flag -header-lines: parse error")),
                  STR("a flag has a bad value"));
}

TEST(help_is_go_s_usage_on_stderr_and_exit_0) {
    str args[] = {STR("-h")};
    struct ran r = run_picker(args, 1, "a\n", STR(""));
    EXPECT_EQ(r.code, 0);
    EXPECT_STR_EQ(buf_str(&r.out), STR(""));
    EXPECT_CONTAINS(buf_str(&r.errout), "Usage of fzt:\n  -accept-nth string\n");
    EXPECT_CONTAINS(buf_str(&r.errout), "  -d string\n    \tField delimiter (shorthand) (default \"\\t\")\n");
    EXPECT_CONTAINS(buf_str(&r.errout), "    \tScore penalty per depth level (with --tiered) (default 5)\n");
    EXPECT_CONTAINS(buf_str(&r.errout), "  -version\n    \tPrint version and exit\n");
    EXPECT_STR_EQ(buf_str(&r.log), STR(""));
    ran_drop(&r);
}

TEST(an_unknown_flag_is_exit_2_and_logged_by_name) {
    str args[] = {STR("--border"), STR("--bogus")};
    struct ran r = run_picker(args, 2, "a\n", STR(""));
    EXPECT_EQ(r.code, 2);
    EXPECT_CONTAINS(buf_str(&r.errout), "flag provided but not defined: -bogus\nUsage of fzt:\n");
    EXPECT_CONTAINS(buf_str(&r.log), " error bad flag error=\"flag provided but not defined: -bogus\" flags=border ");
    EXPECT_CONTAINS(buf_str(&r.log), " exe=");
    EXPECT_CONTAINS(buf_str(&r.log), " version=");
    ran_drop(&r);
}

TEST(a_bad_value_is_logged_without_it) {
    str args[] = {STR("--title"), STR("t"), STR("--header-lines"), STR("C:\\private")};
    struct ran r = run_picker(args, 4, "a\n", STR(""));
    EXPECT_EQ(r.code, 2);
    EXPECT_CONTAINS(buf_str(&r.errout), "invalid value \"C:\\\\private\" for flag -header-lines: parse error\n");
    EXPECT_CONTAINS(buf_str(&r.log), "error=\"a flag has a bad value\" flags=title ");
    EXPECT_NOT_CONTAINS(buf_str(&r.log), "private");
    ran_drop(&r);
}

TEST(version_prints_the_release) {
    str args[] = {STR("--version")};
    struct ran r = run_picker(args, 1, nullptr, STR(""));
    EXPECT_EQ(r.code, 0);
    struct buf want = FZTERM_BUF;
    buf_put(&want, buildinfo_version());
    buf_put_byte(&want, '\n');
    EXPECT_STR_EQ(buf_str(&r.out), buf_str(&want));
    buf_drop(&want);
    ran_drop(&r);
}

TEST(the_delimiter_given_last_wins) {
    str d_last[] = {STR("--delimiter"), STR(";"), STR("-d"), STR(","), STR("--accept-nth"), STR("2"),
                    STR("--filter"), STR("c")};
    struct ran r = run_picker(d_last, 8, "a,b\nc,d\n", STR(""));
    EXPECT_STR_EQ(buf_str(&r.out), STR("d\n"));
    ran_drop(&r);
    str delimiter_last[] = {STR("-d"), STR(";"), STR("--delimiter=,"), STR("--accept-nth"), STR("2"),
                            STR("--filter"), STR("c")};
    r = run_picker(delimiter_last, 7, "a,b\nc,d\n", STR(""));
    EXPECT_STR_EQ(buf_str(&r.out), STR("d\n"));
    ran_drop(&r);
    str d_only[] = {STR("-d"), STR(","), STR("--accept-nth"), STR("1"), STR("--filter"), STR("c")};
    r = run_picker(d_only, 6, "a,b\nc,d\n", STR(""));
    EXPECT_STR_EQ(buf_str(&r.out), STR("c\n"));
    ran_drop(&r);
}

// ---- rows from a pipe

// A reader handing out its text a few bytes at a time, so lines cross reads.
struct dribble {
    str text;
    size_t at;
};

STATUS static enum status dribble_read(void *self, void *buffer, size_t cap, size_t *got, struct error *err) {
    (void)err;
    struct dribble *d = self;
    size_t n = d->text.len - d->at;
    if (n > 3) n = 3;
    if (n > cap) n = cap;
    memcpy(buffer, &d->text.ptr[d->at], n);
    d->at += n;
    *got = n;
    return status_ok;
}

TEST(lines_lose_blanks_and_trailing_carriage_returns) {
    struct dribble d = {STR("apple\r\n\n  \nbanana\r\r\n\r\ncherry"), 0};
    struct fzterm_reader in = {&d, dribble_read};
    struct fzt_strings lines = {0};
    struct error err;
    CHECK_EQ(fzterm_read_lines(&in, false, &lines, &err), status_ok);
    CHECK_EQ(lines.len, (size_t)4);
    EXPECT_STR_EQ(buf_str(&lines.items[0]), STR("apple"));
    EXPECT_STR_EQ(buf_str(&lines.items[1]), STR("  "));
    EXPECT_STR_EQ(buf_str(&lines.items[2]), STR("banana"));
    EXPECT_STR_EQ(buf_str(&lines.items[3]), STR("cherry"));
    fzt_strings_drop(&lines);
}

TEST(a_terminal_is_no_input) {
    struct fzterm_text_reader text = {STR("a\n"), 0};
    struct fzterm_reader in = fzterm_text_reader(&text);
    struct fzt_strings lines = {0};
    struct error err;
    CHECK_EQ(fzterm_read_lines(&in, true, &lines, &err), status_failed);
    EXPECT_STR_EQ(error_text(&err), STR("no input: pipe a list in or pass --yaml"));
    EXPECT_EQ(lines.len, (size_t)0);
}

TEST(a_line_over_a_mebibyte_is_go_s_error) {
    size_t n = (size_t)1024 * 1024 + 1;
    char *big = ALLOC(alloc_heap(), char, n + 1);
    memset(big, 'x', n);
    big[n] = '\n';
    struct fzterm_text_reader text = {{big, n + 1}, 0};
    struct fzterm_reader in = fzterm_text_reader(&text);
    struct fzt_strings lines = {0};
    struct error err;
    EXPECT_EQ(fzterm_read_lines(&in, false, &lines, &err), status_failed);
    EXPECT_STR_EQ(error_text(&err), STR("bufio.Scanner: token too long"));
    fzt_strings_drop(&lines);
    // One byte shorter fits.
    text = (struct fzterm_text_reader){{&big[1], n}, 0};
    in = fzterm_text_reader(&text);
    EXPECT_EQ(fzterm_read_lines(&in, false, &lines, &err), status_ok);
    EXPECT_EQ(lines.len, (size_t)1);
    fzt_strings_drop(&lines);
    ALLOC_DROP(alloc_heap(), big, n + 1);
}

TEST(invalid_utf8_reads_as_rust_s_lossy_text) {
    struct buf out = FZTERM_BUF;
    fzterm_utf8_lossy(STR("a\xE2\x82" "b"), &out);
    EXPECT_STR_EQ(buf_str(&out), STR("a\xEF\xBF\xBD" "b"));
    buf_clear(&out);
    fzterm_utf8_lossy(STR("\xC0\xAF"), &out);
    EXPECT_STR_EQ(buf_str(&out), STR("\xEF\xBF\xBD\xEF\xBF\xBD"));
    buf_clear(&out);
    fzterm_utf8_lossy(STR("\xED\xA0\x80"), &out);
    EXPECT_STR_EQ(buf_str(&out), STR("\xEF\xBF\xBD\xEF\xBF\xBD\xEF\xBF\xBD"));
    buf_clear(&out);
    fzterm_utf8_lossy(STR("\xF0\x9F\x98\x80 \xF0\x9F\x98"), &out);
    EXPECT_STR_EQ(buf_str(&out), STR("\xF0\x9F\x98\x80 \xEF\xBF\xBD"));
    buf_drop(&out);
}

TEST(empty_input_is_exit_1_and_not_logged) {
    struct ran r = run_picker(nullptr, 0, "\n\r\n", STR(""));
    EXPECT_EQ(r.code, 1);
    EXPECT_STR_EQ(buf_str(&r.out), STR(""));
    EXPECT_STR_EQ(buf_str(&r.errout), STR(""));
    EXPECT_STR_EQ(buf_str(&r.log), STR(""));
    ran_drop(&r);
}

TEST(no_pipe_is_exit_2_and_logged) {
    str args[] = {STR("--border")};
    struct ran r = run_picker(args, 1, nullptr, STR(""));
    EXPECT_EQ(r.code, 2);
    EXPECT_STR_EQ(buf_str(&r.errout), STR("fzt: no input: pipe a list in or pass --yaml\n"));
    EXPECT_CONTAINS(buf_str(&r.log),
                    " error couldn't read input error=\"no input: pipe a list in or pass --yaml\" flags=border ");
    ran_drop(&r);
}

// ---- the rows' settings

static void items_of(const char *const *rows, size_t count, struct fzt_config *cfg, str header,
                     struct fzterm_columns cols, str dir, struct fzt_items *items) {
    struct fzt_strings lines = {0};
    for (size_t i = 0; i < count; i++) fzt_strings_push(&lines, str_from(rows[i]));
    fzterm_stdin_items(&lines, cfg, STR("\t"), false, header, cols, dir, items);
    fzt_strings_drop(&lines);
}

TEST(tiered_rows_are_linked_as_a_tree_after_the_header) {
    static const char *const rows[] = {
        "0\tfruits\tf\tx", "1\tapple\ta", "1\tpear\tp\t\tx", "0\tveg\tv", "1\tcarrot\tc",
    };
    struct fzt_config cfg = {.tiered = true};
    struct fzt_items items = {0};
    items_of(rows, 5, &cfg, STR("Name"), (struct fzterm_columns){.checklist = 3, .ticked = 4}, STR(""), &items);
    CHECK_EQ(items.len, (size_t)6);
    EXPECT_EQ(cfg.header_lines, (size_t)1);
    EXPECT_EQ(cfg.tiered, true);
    EXPECT_EQ(items.items[0].depth, (int64_t)-1);
    EXPECT_STR_EQ(buf_str(&items.items[0].fields.items[0]), STR("Name"));
    // Indices count from the first row after the header.
    const struct fzt_item *fruits = &items.items[1], *apple = &items.items[2], *pear = &items.items[3];
    EXPECT_EQ(fruits->parent_idx, (int64_t)-1);
    EXPECT_EQ(fruits->has_children, true);
    CHECK_EQ(fruits->children.len, (size_t)2);
    EXPECT_EQ(fruits->children.items[0], (size_t)1);
    EXPECT_EQ(fruits->children.items[1], (size_t)2);
    EXPECT_EQ(fruits->checklist, true);
    EXPECT_EQ(apple->parent_idx, (int64_t)0);
    EXPECT_STR_EQ(buf_str(&apple->path), STR("fruits \xE2\x80\xBA apple"));
    EXPECT_EQ(apple->checklist, false);
    EXPECT_EQ(apple->ticked, false);
    EXPECT_EQ(pear->ticked, true);
    EXPECT_EQ(items.items[4].parent_idx, (int64_t)-1);
    EXPECT_EQ(items.items[5].parent_idx, (int64_t)3);
    EXPECT_EQ(items.items[4].checklist, false);
    fzt_items_drop(&items);
    fzt_config_drop(&cfg);
}

TEST(input_tags_and_folders_come_from_their_fields) {
    struct buf dir = FZTERM_BUF;
    temp_folder("rows", &dir);
    struct buf sub = FZTERM_BUF;
    platform_path_join(&sub, buf_str(&dir), STR("My Folder"));
    struct error err;
    CHECK_EQ(platform_dir_create_all(buf_str(&sub), &err), status_ok);
    static const char *const rows[] = {"'My Folder'\t\t", "rename\tnew name?\tgit, home", "plain"};
    struct fzt_config cfg = {0};
    struct fzt_items items = {0};
    items_of(rows, 3, &cfg, STR(""), (struct fzterm_columns){.input = 2, .tags = 3}, buf_str(&dir), &items);
    CHECK_EQ(items.len, (size_t)3);
    EXPECT_EQ(cfg.header_lines, (size_t)0);
    EXPECT_EQ(items.items[0].is_dir, true);
    EXPECT_EQ(items.items[0].has_action, false);
    EXPECT_EQ(items.items[0].has_tags, false);
    EXPECT_EQ(items.items[1].is_dir, false);
    EXPECT_EQ(items.items[1].has_action, true);
    EXPECT_STR_EQ(buf_str(&items.items[1].action_kind), STR("input"));
    EXPECT_STR_EQ(buf_str(&items.items[1].action_target), STR("new name?"));
    EXPECT_EQ(items.items[1].has_tags, true);
    CHECK_EQ(items.items[1].tags.len, (size_t)2);
    EXPECT_STR_EQ(buf_str(&items.items[1].tags.items[0]), STR("git"));
    EXPECT_STR_EQ(buf_str(&items.items[1].tags.items[1]), STR("home"));
    EXPECT_EQ(items.items[2].has_action, false);
    fzt_items_drop(&items);
    fzt_config_drop(&cfg);
    fzterm_remove_folder(buf_str(&sub));
    fzterm_remove_folder(buf_str(&dir));
    buf_drop(&sub);
    buf_drop(&dir);
}

// ---- --filter

TEST(filter_ranks_best_first_and_keeps_ties_in_order) {
    str args[] = {STR("--filter"), STR("ap")};
    struct ran r = run_picker(args, 2, "grape\napple pie\nbanana\napricot\n", STR(""));
    EXPECT_EQ(r.code, 0);
    EXPECT_STR_EQ(buf_str(&r.out), STR("apple pie\napricot\ngrape\n"));
    ran_drop(&r);
    str scores[] = {STR("--filter"), STR("ap"), STR("--show-scores")};
    r = run_picker(scores, 3, "apple pie\napricot\n", STR(""));
    EXPECT_STR_EQ(buf_str(&r.out), STR("[score=N:7 D:0 A:0] apple pie\n[score=N:7 D:0 A:0] apricot\n"));
    ran_drop(&r);
}

TEST(filter_skips_the_header_and_penalizes_depth) {
    str header[] = {STR("--header"), STR("Name\tWhat"), STR("--filter"), STR("a")};
    struct ran r = run_picker(header, 4, "a\tb\nc\td\n", STR(""));
    EXPECT_STR_EQ(buf_str(&r.out), STR("a\tb\n"));
    ran_drop(&r);
    str tiered[] = {STR("--tiered"), STR("--filter"), STR("ap"), STR("--show-scores"), STR("--accept-nth"), STR("1")};
    r = run_picker(tiered, 6, "0\tfruits\n1\tapple\n0\tapricot\n", STR(""));
    EXPECT_STR_EQ(buf_str(&r.out), STR("[score=N:7 D:0 A:0] apricot\n[score=N:2 D:0 A:0] apple\n"));
    ran_drop(&r);
    // A row's ancestors match too.
    str ancestors[] = {STR("--tiered"), STR("--filter"), STR("fruits apple"), STR("--accept-nth"), STR("1")};
    r = run_picker(ancestors, 5, "0\tfruits\n1\tapple\n0\tveg\n1\tapple\n", STR(""));
    EXPECT_STR_EQ(buf_str(&r.out), STR("apple\n"));
    ran_drop(&r);
}

// ---- --yaml

TEST(yaml_loads_relative_to_the_folder_with_its_header) {
    struct buf dir = FZTERM_BUF;
    temp_folder("yaml", &dir);
    struct buf menu = FZTERM_BUF;
    platform_path_join(&menu, buf_str(&dir), STR("menu.yaml"));
    struct error err;
    CHECK_EQ(platform_file_write(buf_str(&menu),
                                 STR("- name: one\n  description: first\n- name: two\n  description: second\n"), &err),
             status_ok);
    str args[] = {STR("--yaml"), STR("menu.yaml"), STR("--header"), STR("Name\tWhat"), STR("--filter"), STR("o")};
    struct ran r = run_picker(args, 6, nullptr, buf_str(&dir));
    EXPECT_EQ(r.code, 0);
    EXPECT_STR_EQ(buf_str(&r.out), STR("one\tfirst\ntwo\tsecond\n"));
    ran_drop(&r);
    fzterm_remove_folder(buf_str(&dir));
    buf_drop(&menu);
    buf_drop(&dir);
}

TEST(a_missing_yaml_shows_its_path_and_logs_the_cause_alone) {
    struct buf dir = FZTERM_BUF;
    temp_folder("noyaml", &dir);
    str args[] = {STR("--yaml"), STR("secret.yaml")};
    struct ran r = run_picker(args, 2, nullptr, buf_str(&dir));
    EXPECT_EQ(r.code, 2);
    struct buf path = FZTERM_BUF;
    platform_path_join(&path, buf_str(&dir), STR("secret.yaml"));
    struct buf want = FZTERM_BUF;
    buf_format(&want, "fzt: loading yaml: loading %.*s: open %.*s: ", (int)path.len, path.ptr, (int)path.len,
               path.ptr);
    EXPECT_EQ(str_starts_with(buf_str(&r.errout), buf_str(&want)), true);
    EXPECT_NOT_CONTAINS(buf_str(&r.errout), "os error");
    EXPECT_CONTAINS(buf_str(&r.log), " error couldn't load --yaml error=");
    EXPECT_CONTAINS(buf_str(&r.log), " flags=yaml ");
    EXPECT_NOT_CONTAINS(buf_str(&r.log), "secret");
    ran_drop(&r);
    buf_drop(&want);
    buf_drop(&path);
    fzterm_remove_folder(buf_str(&dir));
    buf_drop(&dir);
}

TEST(a_yaml_that_isnt_a_menu_is_logged_as_such) {
    struct buf dir = FZTERM_BUF;
    temp_folder("badyaml", &dir);
    struct buf menu = FZTERM_BUF;
    platform_path_join(&menu, buf_str(&dir), STR("bad.yaml"));
    struct error err;
    CHECK_EQ(platform_file_write(buf_str(&menu), STR("- name: [\n"), &err), status_ok);
    str args[] = {STR("--yaml"), buf_str(&menu)};
    struct ran r = run_picker(args, 2, nullptr, STR(""));
    EXPECT_EQ(r.code, 2);
    EXPECT_CONTAINS(buf_str(&r.errout), ": parsing ");
    EXPECT_CONTAINS(buf_str(&r.log), "error=\"not a valid menu\" flags=yaml ");
    ran_drop(&r);
    fzterm_remove_folder(buf_str(&dir));
    buf_drop(&menu);
    buf_drop(&dir);
}

TEST(the_os_cause_drops_the_path_and_the_code) {
    EXPECT_STR_EQ(fzterm_os_cause(STR("can't open C:\\a.yaml: The system cannot find the file specified. (os error 2)"),
                                  STR("C:\\a.yaml")),
                  STR("The system cannot find the file specified."));
    EXPECT_STR_EQ(fzterm_os_cause(STR("something else"), STR("x")), STR("something else"));
}

// ---- a stop (ORD-985: a --pane split's caller ending closes its menu, never the process)

// A served screen's frames, dropped; the first one stops the picker when stop is set, so the stop
// comes while the menu is open.
struct stop_screen {
    struct fzterm_stop *stop;
};

STATUS static enum status stop_screen_write(void *self, str bytes, struct error *err) {
    (void)bytes;
    (void)err;
    struct stop_screen *s = self;
    if (s->stop != nullptr) {
        fzterm_stop_now(s->stop);
        s->stop = nullptr;
    }
    return status_ok;
}

// The picker over two rows on a served screen with stop, typed (may be empty) sent first; its
// exit code, and its pick in out.
static int run_stopped(struct fzterm_stop *stop, bool stop_on_draw, const char *typed, struct buf *out) {
    struct stop_screen drawn = {.stop = stop_on_draw ? stop : nullptr};
    struct fzt_served screen;
    struct fzt_served_input input;
    fzt_served_open(&screen, &input, 40, 10, (struct fzt_served_output){.self = &drawn, .write = stop_screen_write});
    if (typed[0] != 0) fzt_served_input(&input, str_from(typed));
    struct buf errout = FZTERM_BUF;
    struct fzterm_text_reader text = {STR("apple\nbanana\n"), 0};
    struct fzterm_io io = {
        .in = fzterm_text_reader(&text),
        .out = out,
        .errout = &errout,
        .screen = &screen,
        .stop = stop,
    };
    int code = fzterm_picker_main(nullptr, 0, &io);
    fzt_served_input_drop(&input);
    buf_drop(&errout);
    return code;
}

TEST(a_picker_stopped_before_its_menu_opens_ends_as_cancelled) {
    struct fzterm_stop stop;
    fzterm_stop_init(&stop);
    fzterm_stop_now(&stop);
    struct buf out = FZTERM_BUF;
    EXPECT_EQ(run_stopped(&stop, false, "", &out), 130);
    EXPECT_STR_EQ(buf_str(&out), STR(""));
    buf_drop(&out);
    fzterm_stop_drop(&stop);
}

TEST(a_picker_stopped_while_its_menu_is_open_ends_as_cancelled) {
    struct fzterm_stop stop;
    fzterm_stop_init(&stop);
    struct buf out = FZTERM_BUF;
    EXPECT_EQ(run_stopped(&stop, true, "", &out), 130);
    EXPECT_STR_EQ(buf_str(&out), STR(""));
    CHECK(fzterm_stop_stopped(&stop));
    buf_drop(&out);
    fzterm_stop_drop(&stop);
}

TEST(a_picker_with_a_stop_still_picks) {
    struct fzterm_stop stop;
    fzterm_stop_init(&stop);
    struct buf out = FZTERM_BUF;
    EXPECT_EQ(run_stopped(&stop, false, "ban\r", &out), 0);
    EXPECT_STR_EQ(buf_str(&out), STR("banana\n"));
    CHECK(!fzterm_stop_stopped(&stop));
    buf_drop(&out);
    fzterm_stop_drop(&stop);
}
