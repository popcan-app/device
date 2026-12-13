# Third-party notices and source metadata

The Popcan device image (`ghcr.io/popcan-app/device:<tag>`) bundles its own `NOTICE`, `LICENSE`, and `LICENSES/` directory (under `/system/etc/popcan/`), along with Go module licence texts under `/system/etc/popcan/licenses/go/`.

The `source` Docker target contains `NOTICE`, `LICENSE`, `LICENSES/`, and this file; no third-party GPL/LGPL Alpine packages are included in the image because routing and NAT are handled directly in `popcan-net`.
