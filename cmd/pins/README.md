# pins

`go run ./cmd/pins versions/16.yaml` reads the versions file and prints one `KEY=value` build argument per line for the `Dockerfile` (`make image`, CI).

It guarantees, or exits non-zero without printing:

- the file is one YAML document with known keys only;
- the redroid image is pinned as `name:tag@sha256:<digest>`;
- every version is a plain token and every checksum a lowercase SHA-256, for both architectures where the component has two;
- Chromium's `release` (printed as `CHROMIUM_RELEASE`, the popcan-app/browser release tag) is `v<major>.<minor>.<patch>` without leading zeros or a dotted four-part Chromium version that then equals `version` (a legacy tag), and its `version` (`CHROMIUM_VERSION`, in the APK asset names) is a dotted four-part Chromium version;
- microG (`services`) and Popcan Store (`store`) name the commit of their source and the certificate their APKs must be signed with.

Its test also checks that the `Dockerfile`'s `REDROID_IMAGE` default, which the formula's image-pin check reads, equals `redroid.image`, that the `Dockerfile` takes every argument printed here, and that `NOTICE` names the pinned releases and source commits of microG and Popcan Store.
