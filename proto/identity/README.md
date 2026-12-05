# identity

The device identity settings popcan-init reads at boot (`POPCAN_<KEY>` variables and `popcan.<key>=` boot arguments), plus `POPCAN_CA_CERTS` and `POPCAN_SYSTEM_PACKAGES`, with the checks popcan-init applies. popcan-init imports this package, so a value the package accepts is a value the device boots with.

- `Settings` lists every key and its default; `Vars` every variable name.
- `ValidateValue` refuses unknown keys, line breaks (a value becomes a `ro.*` property line), values over `MaxValue`, MACs that aren't six hex pairs and codenames outside `[A-Za-z0-9._-]`. Errors never repeat the value.
- `ValidateEnv` checks a whole environment for a container; `Parse` is what popcan-init does with its environment and boot arguments (arguments win and are removed from what `/init` gets).
