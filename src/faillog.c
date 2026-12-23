// fzt's failures in the file log-ship sends to the app log pile (Go: internal/faillog). Every
// home PC can read the pile, so no caller hands this a query, a pick, an item or a path. A line is
// one write, which keeps it whole when several fzts fail at once, and the file rolls to
// fzt.log.old past 1 MiB (logline's).
//
// The file is %LOCALAPPDATA%\fzt\fzt.log on Windows, the cache folder's fzt/fzt.log elsewhere,
// until the world hands every role its log path (kb world-owns-every-log); a caller names another
// with fzterm_log_use (the tests' throwaway file, where the Rust read FZT_LOG).
#include "internal.h"
#include "platform/file.h"

static struct logline_logger fail_log;
static bool fail_log_named;

// Where the log goes when nobody named a file: the Rust's logline::Logger::open("fzt", ...).
static void default_path(struct buf *out) {
    struct buf dir = FZTERM_BUF;
#ifdef _WIN32
    bool found = platform_env(platform_env_localappdata, &dir) && dir.len > 0;
#else
    bool found = platform_env(platform_env_xdg_cache, &dir) && dir.len > 0;
    if (!found) {
        struct buf home = FZTERM_BUF;
        found = platform_env(platform_env_home, &home) && home.len > 0;
        if (found) {
            buf_clear(&dir);
            platform_path_join(&dir, buf_str(&home), STR(".cache"));
        }
        buf_drop(&home);
    }
#endif
    if (found) {
        struct buf folder = FZTERM_BUF;
        platform_path_join(&folder, buf_str(&dir), STR("fzt"));
        platform_path_join(out, buf_str(&folder), STR("fzt.log"));
        buf_drop(&folder);
    }
    buf_drop(&dir);
}

void fzterm_log_use(str path) {
    logline_close(&fail_log);
    logline_logger_open(&fail_log, path);
    fail_log_named = true;
}

void fzterm_log_close(void) {
    logline_close(&fail_log);
    fail_log_named = false;
}

enum : size_t { FAILLOG_FIELDS = 8 };

void fzterm_log_failure(str msg, const struct logline_field *fields, size_t count) {
    if (!fail_log_named) {
        struct buf path = FZTERM_BUF;
        default_path(&path);
        fzterm_log_use(buf_str(&path));
        buf_drop(&path);
    }
    if (count + 2 > FAILLOG_FIELDS) fault("a failure logged with %zu fields", count);
    struct buf exe = FZTERM_BUF;
    struct error err;
    str program = STR("");
    if (platform_current_exe(&exe, &err) == status_ok) program = platform_path_file_name(buf_str(&exe));
    struct logline_field all[FAILLOG_FIELDS];
    for (size_t i = 0; i < count; i++) all[i] = fields[i];
    all[count] = (struct logline_field){STR("exe"), program};
    all[count + 1] = (struct logline_field){STR("version"), buildinfo_version()};
    logline_error(&fail_log, msg, all, count + 2);
    buf_drop(&exe);
}
