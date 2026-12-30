#define _GNU_SOURCE
#include <assert.h>
#include <stdlib.h>
#include <unistd.h>

#include "peer.h"

int main(void) {
  char path[] = "/tmp/popcan-peer-XXXXXX";
  int fd = mkstemp(path);
  assert(fd >= 0);
  FILE *f = fdopen(fd, "w");
  assert(f);
  fprintf(f, "com.example 10150 0 /data/user/0/com.example default 3003,");
  for (int i = 0; i < 4000; i++) fprintf(f, "3003,");
  fprintf(f, "\nx.app.popcan.device 10151 0 /x\napp.popcan.device.evil 10152 0 /x\n");
  fclose(f);
  assert(!may_set(10028, path));
  f = fopen(path, "a");
  assert(f);
  fprintf(f, "app.popcan.device 10028 0 /data/user_de/0/app.popcan.device platform none\n");
  fclose(f);
  assert(may_set(10028, path));
  static const unsigned system[] = {0, 1000, 1001, 1002, 1027, 1073, 2000, 9999, 1001000, 1101002};
  for (unsigned i = 0; i < sizeof system / sizeof *system; i++) assert(may_set(system[i], path));
  static const unsigned apps[] = {10000, 10150, 10151, 10152, 20150, 90000, 99123, 1010028, 1010150, 100010150, 4294967294u};
  for (unsigned i = 0; i < sizeof apps / sizeof *apps; i++) assert(!may_set(apps[i], path));
  unlink(path);
  assert(!may_set(10028, path));
  assert(may_set(1000, path));
  puts("build/init: ok");
}
