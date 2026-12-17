# Third-party notices and source metadata

The Popcan device image (`ghcr.io/popcan-app/device:<tag>`) bundles its own `NOTICE`, `LICENSE`, and `LICENSES/` directory (under `/system/etc/popcan/`), along with Go module licence texts under `/system/etc/popcan/licenses/go/`.

Every image has a source image next to it, `ghcr.io/popcan-app/device:<tag>-source`, with `NOTICE`, `LICENSE`, `LICENSES/`, this file and the source archives below.

## Popcan Store (GPL-3.0-only)

`/system/priv-app/PopcanStore/PopcanStore.apk` is Popcan Store 0.1.0, the APK released by [popcan-app/store](https://github.com/popcan-app/store/releases/tag/v0.1.0), unchanged. Its complete corresponding source, with the libraries it links, is `popcan-store-0.1.0-source.tar.gz`: in the source image, and attached to that release. It is commit `9e6167d7d4326746b367f1a5993695c79dba5303` of that repository. The licence text is `LICENSES/GPL-3.0.txt`.

The store is a program of its own: the system app starts it and talks to it through Android, shares no code with it, and the image works without it.

## microG (Apache-2.0, with LGPL libraries)

`/system/priv-app/GmsCore/GmsCore.apk` and `/system/priv-app/FakeStore/FakeStore.apk` are release [0.3.18.252432-r2](https://github.com/popcan-app/services/releases/tag/0.3.18.252432-r2) of popcan-app/services, unchanged: microG GmsCore commit `f686900c68aa84d1605b52304f6615f3593c6f50` with the patches of popcan-app/services commit `d207c777a845c98c9e89936830f3e7c5a5b832c0`, whose build recipe rebuilds both.

GmsCore links two libraries under the LGPL, used for its maps: VTM (LGPL-3.0, [microg/vtm](https://github.com/microg/vtm)) and the JTS Topology Suite (LGPL-2.1 or later, [locationtech/jts](https://github.com/locationtech/jts)). Their texts are `LICENSES/LGPL-3.0.txt` and `LICENSES/LGPL-2.1.txt`. To use a changed version of either, rebuild GmsCore from the sources above and install it in the image's build.

Nothing else in the image adds GPL or LGPL code to the base: routing and NAT are handled directly in `popcan-net`.
