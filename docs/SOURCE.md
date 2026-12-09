# Source of the Popcan device image's GPL and LGPL programs

This is `ghcr.io/popcan-app/device:<tag>-source`: the complete corresponding source of the GPL and LGPL programs in `ghcr.io/popcan-app/device:<tag>` for the same architecture, built from the same layer that put their binaries into the image.

- `alpine/<package>-<version>/`: the Alpine aports build directory of each package whose files the image carries (`APKBUILD`, patches and other files) at the installed version, and in `distfiles/` the upstream source archives, verified against the `sha512sums` in the `APKBUILD`.
- `alpine/MANIFEST`: the Alpine release, each package's version and aports commit, and which installed package and file of the image came from it.
- `NOTICE`, `LICENSE`, `LICENSES/`: the image's notices and licences.

To rebuild a package, copy its directory into an aports checkout of the `3.22-stable` branch, move the archives from `distfiles/` into abuild's `SRCDEST` and run `abuild -r`.

Extract this image with `docker create --name popcan-source <image> none`, `docker cp popcan-source:/ popcan-source` and `docker rm popcan-source`, or `crane export <image> - | tar -x`.
