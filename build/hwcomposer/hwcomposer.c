#define _GNU_SOURCE
#include "rate.h"
#include <android/log.h>
#include <dlfcn.h>
#include <errno.h>
#include <pthread.h>
#include <stddef.h>
#include <stdint.h>
#include <stdio.h>
#include <stdlib.h>
#include <string.h>
#include <sys/socket.h>
#include <sys/system_properties.h>
#include <sys/un.h>
#include <time.h>
#include <unistd.h>

#define LOGE(...) __android_log_print(ANDROID_LOG_ERROR, "popcan-hwc", __VA_ARGS__)
#define BASE "/vendor/lib64/hw/hwcomposer.redroid.so"
#define SOCKET_NAME "popcan.hwc"
#define PACKAGES_LIST "/data/system/packages.list"
#define DEVICE_PKG "app.popcan.device"
#define HWC_EVENT_VSYNC 0

struct hw_module_t;
struct hw_device_t;

struct hw_module_methods_t {
    int (*open)(const struct hw_module_t* module, const char* id, struct hw_device_t** device);
};

struct hw_module_t {
    uint32_t tag;
    uint16_t module_api_version;
    uint16_t hal_api_version;
    const char* id;
    const char* name;
    const char* author;
    struct hw_module_methods_t* methods;
    void* dso;
    uint64_t reserved[32 - 7];
};

struct hw_device_t {
    uint32_t tag;
    uint32_t version;
    struct hw_module_t* module;
    uint64_t reserved[12];
    int (*close)(struct hw_device_t* device);
};

typedef struct hwc_procs {
    void (*invalidate)(const struct hwc_procs* procs);
    void (*vsync)(const struct hwc_procs* procs, int disp, int64_t timestamp);
    void (*hotplug)(const struct hwc_procs* procs, int disp, int connected);
} hwc_procs_t;

typedef struct hwc_composer_device_1 {
    struct hw_device_t common;
    int (*prepare)(struct hwc_composer_device_1* dev, size_t numDisplays, void** displays);
    int (*set)(struct hwc_composer_device_1* dev, size_t numDisplays, void** displays);
    int (*eventControl)(struct hwc_composer_device_1* dev, int disp, int event, int enabled);
    int (*setPowerMode)(struct hwc_composer_device_1* dev, int disp, int mode);
    int (*query)(struct hwc_composer_device_1* dev, int what, int* value);
    void (*registerProcs)(struct hwc_composer_device_1* dev, hwc_procs_t const* procs);
    void (*dump)(struct hwc_composer_device_1* dev, char* buff, int buff_len);
    int (*getDisplayConfigs)(struct hwc_composer_device_1* dev, int disp, uint32_t* configs, size_t* numConfigs);
    int (*getDisplayAttributes)(struct hwc_composer_device_1* dev, int disp, uint32_t config, const uint32_t* attributes, int32_t* values);
    void* reserved_proc[4];
} hwc_composer_device_1_t;

_Static_assert(offsetof(hwc_composer_device_1_t, prepare) == 120, "prepare offset");
_Static_assert(offsetof(hwc_composer_device_1_t, getDisplayAttributes) == 184, "getDisplayAttributes offset");
_Static_assert(sizeof(hwc_composer_device_1_t) == 224, "hwc_composer_device_1_t size");

struct device {
    hwc_composer_device_1_t dev;
    hwc_composer_device_1_t* base;
    pthread_mutex_t mu;
    pthread_cond_t cond;
    pthread_t vsync_thread;
    pthread_t ctrl_thread;
    const hwc_procs_t* procs;
    int64_t base_ns;
    int64_t boost_until_ns;
    int streams;
    int64_t stream_ns;
    int vsync_on;
    int stop;
    int listen_fd;
    int idle_prop;
};

static const struct hw_module_t* base_module;
static pthread_once_t once = PTHREAD_ONCE_INIT;

static void load(void) {
    void* dso = dlopen(BASE, RTLD_NOW);
    if (!dso) {
        LOGE("dlopen %s: %s", BASE, dlerror());
        return;
    }
    base_module = dlsym(dso, "HMI");
    if (!base_module) LOGE("no HMI in %s", BASE);
}

static const struct hw_module_t* real_mod(void) {
    pthread_once(&once, load);
    return base_module;
}

static int64_t mono_ns(void) {
    struct timespec ts;
    clock_gettime(CLOCK_MONOTONIC, &ts);
    return (int64_t)ts.tv_sec * 1000000000LL + ts.tv_nsec;
}

static int64_t read_base_period(void) {
    char buf[PROP_VALUE_MAX] = {0};
    if (__system_property_get("ro.boot.redroid_fps", buf) > 0) {
        int fps = atoi(buf);
        if (fps >= 1 && fps <= 120) return 1000000000LL / fps;
    }
    return 1000000000LL / 30;
}

static uid_t device_app_uid(void) {
    FILE* f = fopen(PACKAGES_LIST, "re");
    if (!f) return (uid_t)-1;
    char line[512];
    uid_t found = (uid_t)-1;
    size_t n = strlen(DEVICE_PKG);
    while (fgets(line, sizeof(line), f)) {
        if (strncmp(line, DEVICE_PKG, n) == 0 && line[n] == ' ') {
            unsigned long u = strtoul(line + n + 1, NULL, 10);
            if (u >= 10000 && u < 20000) found = (uid_t)u;
            break;
        }
    }
    fclose(f);
    return found;
}

static int allowed_peer(int fd) {
    struct ucred cred;
    socklen_t len = sizeof(cred);
    if (getsockopt(fd, SOL_SOCKET, SO_PEERCRED, &cred, &len) != 0) return 0;
    if (cred.uid == 0 || cred.uid == 1000) return 1;
    uid_t app = device_app_uid();
    return app != (uid_t)-1 && cred.uid == app;
}

static void update_idle_prop(struct device* d, int64_t now) {
    int idle = d->streams == 0 && now >= d->boost_until_ns;
    if (d->idle_prop != idle) {
        d->idle_prop = idle;
        __system_property_set("debug.popcan.hwc.idle", idle ? "1" : "0");
    }
}

static void* vsync_main(void* arg) {
    struct device* d = arg;
    int64_t next_ns = mono_ns();
    pthread_mutex_lock(&d->mu);
    while (!d->stop) {
        if (!d->vsync_on || !d->procs || !d->procs->vsync) {
            pthread_cond_wait(&d->cond, &d->mu);
            next_ns = mono_ns();
            continue;
        }
        int64_t now = mono_ns();
        update_idle_prop(d, now);
        int64_t period = popcan_vsync_period(d->base_ns, d->streams, d->stream_ns, now, d->boost_until_ns);
        if (next_ns > now + period) next_ns = now + period;
        if (now < next_ns) {
            struct timespec ts = {.tv_sec = next_ns / 1000000000LL, .tv_nsec = next_ns % 1000000000LL};
            pthread_cond_timedwait(&d->cond, &d->mu, &ts);
            continue;
        }
        const hwc_procs_t* procs = d->procs;
        int64_t stamp = now;
        next_ns = now + period;
        pthread_mutex_unlock(&d->mu);
        procs->vsync(procs, 0, stamp);
        pthread_mutex_lock(&d->mu);
    }
    pthread_mutex_unlock(&d->mu);
    return NULL;
}

static void handle_client(struct device* d, int fd) {
    char buf[64];
    ssize_t n = recv(fd, buf, sizeof(buf) - 1, 0);
    if (n <= 0) return;
    buf[n] = 0;
    pthread_mutex_lock(&d->mu);
    if (strncmp(buf, "streams ", 8) == 0) {
        char* rest = NULL;
        long s = strtol(buf + 8, &rest, 10);
        if (s < 0) s = 0;
        if (s > 64) s = 64;
        d->streams = (int)s;
        long fps = rest && *rest == ' ' ? strtol(rest + 1, NULL, 10) : 0;
        d->stream_ns = popcan_stream_period(fps > 0 && fps <= 1000 ? (int)fps : 0);
        update_idle_prop(d, mono_ns());
        pthread_cond_broadcast(&d->cond);
    } else if (strncmp(buf, "boost", 5) == 0) {
        int64_t now = mono_ns();
        int64_t until = now + POPCAN_BOOST_HOLD_NS;
        if (until > d->boost_until_ns) d->boost_until_ns = until;
        update_idle_prop(d, now);
        pthread_cond_broadcast(&d->cond);
    }
    pthread_mutex_unlock(&d->mu);
}

static void* ctrl_main(void* arg) {
    struct device* d = arg;
    for (;;) {
        int fd = accept4(d->listen_fd, NULL, NULL, SOCK_CLOEXEC);
        if (fd < 0) {
            if (errno == EINTR) continue;
            break;
        }
        struct timeval tv = {.tv_sec = 1, .tv_usec = 0};
        setsockopt(fd, SOL_SOCKET, SO_RCVTIMEO, &tv, sizeof(tv));
        if (allowed_peer(fd)) handle_client(d, fd);
        close(fd);
    }
    return NULL;
}

static int open_ctrl_socket(void) {
    int fd = socket(AF_UNIX, SOCK_STREAM | SOCK_CLOEXEC, 0);
    if (fd < 0) return -1;
    struct sockaddr_un addr;
    memset(&addr, 0, sizeof(addr));
    addr.sun_family = AF_UNIX;
    size_t len = strlen(SOCKET_NAME);
    memcpy(addr.sun_path + 1, SOCKET_NAME, len);
    socklen_t addrlen = (socklen_t)(offsetof(struct sockaddr_un, sun_path) + 1 + len);
    if (bind(fd, (struct sockaddr*)&addr, addrlen) != 0 || listen(fd, 8) != 0) {
        close(fd);
        return -1;
    }
    return fd;
}

static int hwc_prepare(hwc_composer_device_1_t* dev, size_t n, void** list) {
    struct device* d = (struct device*)dev;
    return d->base->prepare(d->base, n, list);
}

static int hwc_set(hwc_composer_device_1_t* dev, size_t n, void** list) {
    struct device* d = (struct device*)dev;
    return d->base->set(d->base, n, list);
}

static int hwc_event_control(hwc_composer_device_1_t* dev, int disp, int event, int enabled) {
    struct device* d = (struct device*)dev;
    if (disp != 0 || event != HWC_EVENT_VSYNC || (enabled != 0 && enabled != 1)) return -EINVAL;
    pthread_mutex_lock(&d->mu);
    d->vsync_on = enabled;
    pthread_cond_broadcast(&d->cond);
    pthread_mutex_unlock(&d->mu);
    return 0;
}

static int hwc_power_mode(hwc_composer_device_1_t* dev, int disp, int mode) {
    struct device* d = (struct device*)dev;
    return d->base->setPowerMode ? d->base->setPowerMode(d->base, disp, mode) : 0;
}

static int hwc_query(hwc_composer_device_1_t* dev, int what, int* value) {
    struct device* d = (struct device*)dev;
    return d->base->query ? d->base->query(d->base, what, value) : -EINVAL;
}

static void hwc_register_procs(hwc_composer_device_1_t* dev, const hwc_procs_t* procs) {
    struct device* d = (struct device*)dev;
    pthread_mutex_lock(&d->mu);
    d->procs = procs;
    pthread_cond_broadcast(&d->cond);
    pthread_mutex_unlock(&d->mu);
}

static void hwc_dump(hwc_composer_device_1_t* dev, char* buff, int len) {
    struct device* d = (struct device*)dev;
    if (d->base->dump) d->base->dump(d->base, buff, len);
    else if (len > 0) buff[0] = 0;
}

static int hwc_get_configs(hwc_composer_device_1_t* dev, int disp, uint32_t* configs, size_t* num) {
    struct device* d = (struct device*)dev;
    return d->base->getDisplayConfigs(d->base, disp, configs, num);
}

static int hwc_get_attrs(hwc_composer_device_1_t* dev, int disp, uint32_t cfg, const uint32_t* attrs, int32_t* vals) {
    struct device* d = (struct device*)dev;
    return d->base->getDisplayAttributes(d->base, disp, cfg, attrs, vals);
}

static int hwc_close(struct hw_device_t* dev) {
    struct device* d = (struct device*)dev;
    pthread_mutex_lock(&d->mu);
    d->stop = 1;
    pthread_cond_broadcast(&d->cond);
    pthread_mutex_unlock(&d->mu);
    if (d->listen_fd >= 0) {
        shutdown(d->listen_fd, SHUT_RDWR);
        close(d->listen_fd);
    }
    pthread_join(d->vsync_thread, NULL);
    if (d->listen_fd >= 0) pthread_join(d->ctrl_thread, NULL);
    int err = d->base->common.close(&d->base->common);
    pthread_cond_destroy(&d->cond);
    pthread_mutex_destroy(&d->mu);
    free(d);
    return err;
}

static int mod_open(const struct hw_module_t* module, const char* id, struct hw_device_t** out) {
    const struct hw_module_t* r = real_mod();
    if (!r) return -ENODEV;
    struct hw_device_t* base_hw = NULL;
    int err = r->methods->open(r, id, &base_hw);
    if (err || strcmp(id, "composer") != 0) {
        *out = base_hw;
        return err;
    }
    struct device* d = calloc(1, sizeof(*d));
    if (!d) {
        base_hw->close(base_hw);
        return -ENOMEM;
    }
    d->base = (hwc_composer_device_1_t*)base_hw;
    if (d->base->eventControl) d->base->eventControl(d->base, 0, HWC_EVENT_VSYNC, 0);
    d->dev = *d->base;
    d->dev.common.module = (struct hw_module_t*)module;
    d->dev.common.close = hwc_close;
    d->dev.prepare = hwc_prepare;
    d->dev.set = hwc_set;
    d->dev.eventControl = hwc_event_control;
    d->dev.setPowerMode = hwc_power_mode;
    d->dev.query = hwc_query;
    d->dev.registerProcs = hwc_register_procs;
    d->dev.dump = hwc_dump;
    d->dev.getDisplayConfigs = hwc_get_configs;
    d->dev.getDisplayAttributes = hwc_get_attrs;
    d->base_ns = read_base_period();
    d->listen_fd = -1;
    d->idle_prop = -1;
    pthread_mutex_init(&d->mu, NULL);
    pthread_condattr_t cattr;
    pthread_condattr_init(&cattr);
    pthread_condattr_setclock(&cattr, CLOCK_MONOTONIC);
    pthread_cond_init(&d->cond, &cattr);
    pthread_condattr_destroy(&cattr);
    if (pthread_create(&d->vsync_thread, NULL, vsync_main, d) != 0) {
        pthread_cond_destroy(&d->cond);
        pthread_mutex_destroy(&d->mu);
        base_hw->close(base_hw);
        free(d);
        return -ENOMEM;
    }
    d->listen_fd = open_ctrl_socket();
    if (d->listen_fd >= 0 && pthread_create(&d->ctrl_thread, NULL, ctrl_main, d) != 0) {
        close(d->listen_fd);
        d->listen_fd = -1;
    }
    *out = &d->dev.common;
    return 0;
}

static struct hw_module_methods_t methods = {.open = mod_open};

__attribute__((visibility("default"))) struct hw_module_t HMI = {
    .tag = 0x48574d54,
    .module_api_version = 1,
    .hal_api_version = 0,
    .id = "hwcomposer",
    .name = "Popcan hwcomposer",
    .author = "Popcan",
    .methods = &methods,
};
