#!/system/bin/sh

setprop debug.stagefright.c2inputsurface -1
setprop debug.stagefright.ccodec 4
if [ "$(getprop ro.boot.redroid_gpu_mode guest)" = guest ] && [ -e /dev/dma_heap/system ]; then
    setprop debug.stagefright.c2-poolmask 327680
else
    setprop debug.stagefright.c2-poolmask 851968
fi
