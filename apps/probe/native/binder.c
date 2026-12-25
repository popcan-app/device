#include <errno.h>
#include <fcntl.h>
#include <linux/android/binder.h>
#include <stdio.h>
#include <string.h>
#include <sys/ioctl.h>
#include <sys/mman.h>
#include <sys/syscall.h>
#include <sys/wait.h>
#include <unistd.h>

#ifdef __x86_64__
static int narrow(int fd, unsigned cmd, void *arg) {
    int r;
    __asm__ volatile("int $0x80" : "=a"(r) : "0"(54), "b"(fd), "c"(cmd), "d"((unsigned)(unsigned long)arg)
                     : "memory", "cc", "r8", "r9", "r10", "r11");
    return r < 0 ? -r : 0;
}

static int narrowed(int fd, unsigned cmd, void *arg) {
    int status;
    pid_t pid = fork();
    if (pid == 0) _exit(narrow(fd, cmd, arg));
    if (pid < 0 || waitpid(pid, &status, 0) != pid) return -1;
    return WIFEXITED(status) ? WEXITSTATUS(status) : -1;
}
#endif

int main(void) {
    void *arg = mmap((void *)0x10000000, 4096, PROT_READ | PROT_WRITE, MAP_PRIVATE | MAP_ANONYMOUS, -1, 0);
    int fd = open("/dev/binder", O_RDWR | O_CLOEXEC);
    if (fd < 0 || arg == MAP_FAILED) {
        printf("open %d\n", errno);
        return 1;
    }
    struct { const char *name; unsigned long cmd; } calls[] = {
        {"version", BINDER_VERSION}, {"freeze", BINDER_FREEZE}, {"state", BINDER_GET_FROZEN_INFO}};
    for (unsigned i = 0; i < 3; i++) {
        memset(arg, 0, 4096);
        printf("%s=%d ", calls[i].name, syscall(SYS_ioctl, fd, calls[i].cmd, arg) < 0 ? errno : 0);
        memset(arg, 0, 4096);
        printf("%s-high=%d ", calls[i].name, syscall(SYS_ioctl, fd, calls[i].cmd | 1UL << 32, arg) < 0 ? errno : 0);
#ifdef __x86_64__
        memset(arg, 0, 4096);
        printf("%s-32=%d ", calls[i].name, narrowed(fd, calls[i].cmd, arg));
#endif
    }
    printf("\n");
    return 0;
}
