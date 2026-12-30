#include <stdio.h>
#include <string.h>

#define PER_USER 100000
#define FIRST_APP 10000
#define OWNER "app.popcan.device "

static int may_set(unsigned uid, const char *packages) {
  if (uid % PER_USER < FIRST_APP) return 1;
  FILE *f = fopen(packages, "re");
  if (!f) return 0;
  char line[8192];
  unsigned owner = 0;
  int start = 1;
  while (fgets(line, sizeof line, f)) {
    if (start && strncmp(line, OWNER, sizeof OWNER - 1) == 0 && sscanf(line + sizeof OWNER - 1, "%u", &owner) == 1) break;
    start = strchr(line, '\n') != NULL;
  }
  fclose(f);
  return owner != 0 && uid == owner;
}
