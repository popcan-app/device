#define _GNU_SOURCE
#include <dlfcn.h>
#include <unistd.h>

int selinux_status_updated(void) {
  static int enabled = -1;
  static int (*real)(void);
  if (enabled < 0) enabled = access("/sys/fs/selinux/status", R_OK) == 0;
  if (!enabled) return 0;
  if (!real) real = (int (*)(void))dlsym(RTLD_NEXT, "selinux_status_updated");
  return real ? real() : 0;
}
