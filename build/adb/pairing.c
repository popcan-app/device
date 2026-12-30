// libandroid_servers.so links against the pairing server of adb's module, which the image doesn't have.
#include <stddef.h>
#include <stdint.h>

void *pairing_server_new_no_cert(const uint8_t *secret, size_t length, const void *info, int port) {
    (void)secret, (void)length, (void)info, (void)port;
    return NULL;
}

uint16_t pairing_server_start(void *server, void *callback, void *opaque) {
    (void)server, (void)callback, (void)opaque;
    return 0;
}

void pairing_server_destroy(void *server) { (void)server; }
