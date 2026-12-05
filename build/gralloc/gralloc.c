#include <dlfcn.h>
#include <errno.h>
#include <pthread.h>
#include <stddef.h>
#include <stdint.h>
#include <stdlib.h>
#include <string.h>
#include <android/log.h>

#define LOGE(...) __android_log_print(ANDROID_LOG_ERROR, "popcan-gralloc", __VA_ARGS__)
#define BASE "/vendor/lib64/hw/gralloc.redroid.so"

typedef const struct native_handle* buffer_handle_t;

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

struct android_ycbcr {
    void* y;
    void* cb;
    void* cr;
    size_t ystride;
    size_t cstride;
    size_t chroma_step;
    uint32_t reserved[8];
};

typedef struct gralloc_module_t {
    struct hw_module_t common;
    int (*registerBuffer)(const struct gralloc_module_t* m, buffer_handle_t h);
    int (*unregisterBuffer)(const struct gralloc_module_t* m, buffer_handle_t h);
    int (*lock)(const struct gralloc_module_t* m, buffer_handle_t h, int usage, int l, int t, int w, int hh, void** vaddr);
    int (*unlock)(const struct gralloc_module_t* m, buffer_handle_t h);
    int (*perform)(const struct gralloc_module_t* m, int op, ...);
    int (*lock_ycbcr)(const struct gralloc_module_t* m, buffer_handle_t h, int usage, int l, int t, int w, int hh,
                      struct android_ycbcr* ycbcr);
    void* async[3];
    void* sizes[2];
    void* reserved_proc[1];
} gralloc_module_t;

typedef struct alloc_device_t {
    struct hw_device_t common;
    int (*alloc)(struct alloc_device_t* dev, int w, int h, int format, int usage, buffer_handle_t* handle, int* stride);
    int (*free)(struct alloc_device_t* dev, buffer_handle_t handle);
    void (*dump)(struct alloc_device_t* dev, char* buf, int len);
    void* reserved_proc[7];
} alloc_device_t;

struct base_handle {
    int version, num_fds, num_ints;
    int fd, magic, flags, size, offset;
    uint64_t base;
    int pid;
};

struct layout {
    uint32_t magic, width, height, ystride, cstride, cb, cr;
};

enum {
    FORMAT_RGBA_8888 = 1,
    FORMAT_BLOB = 0x21,
    FORMAT_YCBCR_420_888 = 0x23,
    USAGE_SW_WRITE_OFTEN = 0x30,
    LAYOUT_MAGIC = 0x59555650,
    LAYOUT_SPACE = 4096,
};

struct device {
    alloc_device_t dev;
    alloc_device_t* base;
};

static const gralloc_module_t* base_module;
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

static const gralloc_module_t* real(void) {
    pthread_once(&once, load);
    return base_module;
}

static uint32_t align(uint32_t v, uint32_t a) { return (v + a - 1) / a * a; }

static const struct layout* layout_of(buffer_handle_t h, uint8_t* base) {
    const struct base_handle* b = (const struct base_handle*)h;
    if (b->version != 12 || b->num_fds != 1 || b->num_ints != 8 || b->size < LAYOUT_SPACE) return NULL;
    const struct layout* l = (const struct layout*)(base + b->size - LAYOUT_SPACE);
    return l->magic == LAYOUT_MAGIC ? l : NULL;
}

static int mod_register(const gralloc_module_t* m, buffer_handle_t h) {
    (void)m;
    return real()->registerBuffer(real(), h);
}

static int mod_unregister(const gralloc_module_t* m, buffer_handle_t h) {
    (void)m;
    return real()->unregisterBuffer(real(), h);
}

static int mod_lock(const gralloc_module_t* m, buffer_handle_t h, int usage, int l, int t, int w, int hh, void** vaddr) {
    (void)m;
    return real()->lock(real(), h, usage, l, t, w, hh, vaddr);
}

static int mod_unlock(const gralloc_module_t* m, buffer_handle_t h) {
    (void)m;
    return real()->unlock(real(), h);
}

static int mod_lock_ycbcr(const gralloc_module_t* m, buffer_handle_t h, int usage, int l, int t, int w, int hh,
                          struct android_ycbcr* out) {
    (void)m;
    void* p = NULL;
    int err = real()->lock(real(), h, usage, l, t, w, hh, &p);
    if (err) return err;
    const struct layout* y = layout_of(h, p);
    if (!y) {
        real()->unlock(real(), h);
        return -EINVAL;
    }
    uint8_t* base = p;
    memset(out, 0, sizeof(*out));
    out->y = base + (size_t)t * y->ystride + l;
    out->cb = base + y->cb + (size_t)(t / 2) * y->cstride + l / 2;
    out->cr = base + y->cr + (size_t)(t / 2) * y->cstride + l / 2;
    out->ystride = y->ystride;
    out->cstride = y->cstride;
    out->chroma_step = 1;
    return 0;
}

static int dev_alloc(alloc_device_t* d, int w, int h, int format, int usage, buffer_handle_t* handle, int* stride) {
    alloc_device_t* b = ((struct device*)d)->base;
    if (format != FORMAT_YCBCR_420_888 && format != FORMAT_BLOB) return b->alloc(b, w, h, format, usage, handle, stride);
    if (w <= 0 || h <= 0) return -EINVAL;
    if (format == FORMAT_BLOB) {
        int s = 0;
        int err = b->alloc(b, align((uint32_t)w, 4) / 4, h, FORMAT_RGBA_8888, usage, handle, &s);
        if (!err) *stride = w;
        return err;
    }
    struct layout y = {LAYOUT_MAGIC, (uint32_t)w, (uint32_t)h, align((uint32_t)w, 32), 0, 0, 0};
    y.cstride = y.ystride / 2;
    y.cb = y.ystride * y.height;
    y.cr = y.cb + y.cstride * align(y.height, 2) / 2;
    uint64_t need = (uint64_t)y.cr + (uint64_t)y.cstride * align(y.height, 2) / 2 + LAYOUT_SPACE;
    uint64_t rows = (need + (uint64_t)y.ystride * 4 - 1) / ((uint64_t)y.ystride * 4);
    if (rows > 0x7fffffff / (y.ystride * 4)) return -EINVAL;
    int s = 0;
    int err = b->alloc(b, (int)y.ystride, (int)rows, FORMAT_RGBA_8888, usage | USAGE_SW_WRITE_OFTEN, handle, &s);
    if (err) return err;
    const struct base_handle* bh = (const struct base_handle*)*handle;
    void* p = NULL;
    if ((uint64_t)bh->size < need || real()->lock(real(), *handle, USAGE_SW_WRITE_OFTEN, 0, 0, (int)y.ystride, (int)rows, &p)) {
        b->free(b, *handle);
        *handle = NULL;
        return -ENOMEM;
    }
    memcpy((uint8_t*)p + bh->size - LAYOUT_SPACE, &y, sizeof(y));
    real()->unlock(real(), *handle);
    *stride = (int)y.ystride;
    return 0;
}

static int dev_free(alloc_device_t* d, buffer_handle_t handle) {
    alloc_device_t* b = ((struct device*)d)->base;
    return b->free(b, handle);
}

static void dev_dump(alloc_device_t* d, char* buf, int len) {
    alloc_device_t* b = ((struct device*)d)->base;
    if (b->dump) b->dump(b, buf, len);
    else if (len > 0) buf[0] = 0;
}

static int dev_close(struct hw_device_t* d) {
    struct device* p = (struct device*)d;
    int err = p->base->common.close(&p->base->common);
    free(p);
    return err;
}

static int mod_open(const struct hw_module_t* module, const char* id, struct hw_device_t** out) {
    const gralloc_module_t* r = real();
    if (!r) return -ENODEV;
    struct hw_device_t* d = NULL;
    int err = r->common.methods->open(&r->common, id, &d);
    if (err || strcmp(id, "gpu0") != 0) {
        *out = d;
        return err;
    }
    struct device* p = calloc(1, sizeof(*p));
    if (!p) {
        d->close(d);
        return -ENOMEM;
    }
    p->base = (alloc_device_t*)d;
    p->dev = *p->base;
    p->dev.common.module = (struct hw_module_t*)module;
    p->dev.common.close = dev_close;
    p->dev.alloc = dev_alloc;
    p->dev.free = dev_free;
    p->dev.dump = dev_dump;
    *out = &p->dev.common;
    return 0;
}

static struct hw_module_methods_t methods = {.open = mod_open};

__attribute__((visibility("default"))) gralloc_module_t HMI = {
    .common =
        {
            .tag = 0x48574d54,
            .module_api_version = 2,
            .hal_api_version = 0,
            .id = "gralloc",
            .name = "Popcan gralloc",
            .author = "Popcan",
            .methods = &methods,
        },
    .registerBuffer = mod_register,
    .unregisterBuffer = mod_unregister,
    .lock = mod_lock,
    .unlock = mod_unlock,
    .lock_ycbcr = mod_lock_ycbcr,
};
