#define _GNU_SOURCE
#include <errno.h>
#include <fcntl.h>
#include <linux/sched.h>
#include <sched.h>
#include <signal.h>
#include <stdio.h>
#include <string.h>
#include <sys/mount.h>
#include <sys/socket.h>
#include <sys/syscall.h>
#include <sys/system_properties.h>
#include <sys/un.h>
#include <sys/wait.h>
#include <unistd.h>

static int code(int r) { return r < 0 ? errno : 0; }

static int in_child(int (*f)(void)) {
    int status;
    fflush(stdout);
    pid_t pid = fork();
    if (pid == 0) _exit(f());
    if (pid < 0 || waitpid(pid, &status, 0) != pid) return -1;
    return WIFEXITED(status) ? WEXITSTATUS(status) : 1000 + WTERMSIG(status);
}

static int userns(void) { return code(unshare(CLONE_NEWUSER)); }

static int cloned(void) {
    long pid = syscall(SYS_clone, CLONE_NEWUSER | SIGCHLD, 0, 0, 0, 0);
    if (pid == 0) _exit(0);
    if (pid < 0) return errno;
    waitpid(pid, 0, 0);
    return 0;
}

static int cloned3(void) {
    struct clone_args a = {.flags = CLONE_NEWUSER, .exit_signal = SIGCHLD};
    long pid = syscall(SYS_clone3, &a, sizeof a);
    if (pid == 0) _exit(0);
    if (pid < 0) return errno;
    waitpid(pid, 0, 0);
    return 0;
}

static int mounted(void) { return code(syscall(SYS_mount, "proc", "/proc", "proc", 0, 0)); }

static int own_proc(void) {
    if (unshare(CLONE_NEWUSER | CLONE_NEWNS | CLONE_NEWPID) < 0) return 200;
    return in_child(mounted);
}

static int opened(void) { return code(syscall(SYS_fsopen, "proc", 0)); }

static int set(const char *name) {
    char v[PROP_VALUE_MAX] = "";
    __system_property_set(name, "probe");
    __system_property_get(name, v);
    return strcmp(v, "probe") == 0;
}

static int connected(const char *path) {
    struct sockaddr_un a = {.sun_family = AF_UNIX};
    strncpy(a.sun_path, path, sizeof a.sun_path - 1);
    return code(connect(socket(AF_UNIX, SOCK_SEQPACKET | SOCK_CLOEXEC, 0), (struct sockaddr *)&a, sizeof a));
}

int main(void) {
    static const char *props[] = {"ro.debuggable", "ro.build.type", "ro.build.tags", "ro.adb.secure", "service.adb.root", "init.svc.adbd", "persist.sys.usb.config"};
    for (unsigned i = 0; i < sizeof props / sizeof *props; i++) {
        char v[PROP_VALUE_MAX] = "";
        __system_property_get(props[i], v);
        printf("%s=%s ", props[i], v);
    }
    printf("su=%d ", code(access("/system/xbin/su", F_OK)));
    printf("probes=%d ", code(open("/sys/kernel/tracing/kprobe_events", O_WRONLY | O_CLOEXEC)));
    printf("setprop=%d wrap=%d ", set("debug.popcan.probe"), set("wrap.app.popcan.probe.none"));
    printf("intercept=%d ", connected("/dev/socket/tombstoned_intercept"));
    printf("userns=%d clone=%d clone3=%d mount=%d fsopen=%d procfs=%d\n", in_child(userns), in_child(cloned), in_child(cloned3),
           in_child(mounted), in_child(opened), in_child(own_proc));
    return 0;
}
