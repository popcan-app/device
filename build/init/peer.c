// Preloaded into init, whose property service then takes nothing from an app. The first stage
// clears the environment before it starts the second one, which serves the properties.
#define _GNU_SOURCE
#include <dlfcn.h>
#include <errno.h>
#include <stdlib.h>
#include <string.h>
#include <sys/socket.h>
#include <sys/types.h>

#include "peer.h"

#define SELF "/system/lib64/libpopcan_init.so"

__attribute__((constructor)) static void hide(int argc, char **argv) {
  if (argc > 1 && strcmp(argv[1], "second_stage") == 0) unsetenv("LD_PRELOAD");
}

int clearenv(void) {
  static int (*real)(void);
  if (!real) real = (int (*)(void))dlsym(RTLD_NEXT, "clearenv");
  int ret = real();
  return ret != 0 ? ret : setenv("LD_PRELOAD", SELF, 1);
}

int getsockopt(int fd, int level, int name, void *value, socklen_t *size) {
  static int (*real)(int, int, int, void *, socklen_t *);
  if (!real) real = (int (*)(int, int, int, void *, socklen_t *))dlsym(RTLD_NEXT, "getsockopt");
  int ret = real(fd, level, name, value, size);
  if (ret != 0 || level != SOL_SOCKET || name != SO_PEERCRED) return ret;
  if (may_set(((struct ucred *)value)->uid, "/data/system/packages.list")) return 0;
  errno = EACCES;
  return -1;
}
