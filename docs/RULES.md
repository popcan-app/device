<!-- formula-rules v3 -->
# Rules

The rules every repository of the popcan-app workspace follows. This file is normative: "must" and "never" are requirements, "should" is the default that needs a reason recorded in `docs/DECISIONS.md` to depart from. It is generic on purpose; facts about one repository (its packages, its trust boundaries, its extra rules) live in that repository's `AGENTS.md` and `docs/`.

The source of this file is `docs/RULES.md` in the formula repository. Every other repository holds a byte-identical copy written by `formula sync`. A repository may add stricter rules in its own `AGENTS.md`; it never loosens these except through an exception (EXC-1).

Each rule has an id. When a rule is enforced automatically, the ids of the `formula check` checks that enforce it follow the rule as **Checks:**. Rules without checks are covered by the review checklist in formula's `docs/REVIEW.md`; being unchecked never makes a rule optional.

## AGT: how the rules reach every repository

- **AGT-1. One copy, synced.** `docs/RULES.md` is written only by `formula sync`, never edited by hand. A change to the rules is a change to formula, followed by `formula sync` in each repository in the same piece of work. **Checks:** `RULES-COPY`.
- **AGT-2. AGENTS.md links the rules first.** Every repository has an `AGENTS.md` whose first paragraph tells the reader to read [docs/RULES.md](RULES.md) first, followed by what is specific to that repository: what it is, its layout, its status, its documents, its extra rules. **Checks:** `RULES-AGENTS`.
- **AGT-3. CLAUDE.md imports the rules.** Every repository has a `CLAUDE.md` with the lines `@docs/RULES.md`, `@AGENTS.md` and `@AGENTS.local.md`, so the rules are in context at the start of every session; `AGENTS.local.md` exists only on machines that have one. **Checks:** `RULES-AGENTS`.
- **AGT-4. Local notes stay local.** `AGENTS.local.md` and `CLAUDE.local.md` hold notes for one machine: the language of conversation, local paths, standing permissions (WORK-5). Both are listed in `.gitignore` and never committed.
- **AGT-5. Every repository declares itself.** The root holds a `formula.toml` whose `[repo] name` exists in formula's `registry.toml`. The registry gives each repository its `status` (active, planned, retired), `stack` (go, ts, go+ts, image), `visibility` and the siblings it may depend on (`deps`); `formula.toml` never restates them. **Checks:** `CFG-MISSING`, `CFG-INVALID`.
- **AGT-6. Shared scripts are copies.** `scripts/check-fast.sh`, `scripts/fuzz.sh`, `scripts/siblings-refs.sh` and `scripts/check-cla.sh` are installed by `formula sync` from formula's `shared/` and never edited in place; improvements go to formula. `Makefile`, `mise.toml`, `.golangci.yml`, `.oxlintrc.json`, `.oxfmtrc.json`, `bunfig.toml`, `.gitignore` and the CI workflows start from formula's `templates/` and may grow repository-specific entries. **Checks:** `SHARED-SCRIPTS`.
- **AGT-7. `formula check` is part of the gate.** The `check` target of the root `Makefile` runs `formula check "$PWD"` (an installed `formula`, else the formula checkout beside the repository, as in formula's `templates/Makefile-*`), and CI runs `make check`. Every manifest and file formula reads must be readable by it: parsable, within its size limits, not a symlink. **Checks:** `SHARED-GATE`, `MOD-MANIFEST`, `REPO-READ`.

## WORK: working in a repository

- **WORK-1. Done means green.** A change is done only when `make check` passes. Fuzz, load, container, network and end-to-end suites run through their own targets (`make fuzz`, `make load`, `make it`, `make network`, `make e2e`) when the change touches what they cover. **Checks:** `SHARED-GATE`.
- **WORK-2. Pinned toolchains.** Go, Bun, golangci-lint and every other tool are pinned in `mise.toml`; `go.mod`'s `go` line equals the pinned Go; the root `package.json` names `packageManager: "bun@<version>"`; installs use `bun install --frozen-lockfile`. Run tools through `mise exec --` (or a shell mise activated), never through a binary that ignores the pin.
- **WORK-3. Stay inside the repository.** Tools never rewrite files of a sibling: no `golangci-lint fmt`, `gofmt -w`, `oxfmt` or `bun install` across a `go.work` or a path into a sibling. A change a sibling needs goes to that sibling.
- **WORK-4. Shared build resources.** Never `go clean -cache -modcache`, wipe `~/.bun/install/cache` or a Docker builder another repository uses. Check free disk before image builds; redroid and Chromium images take tens of gigabytes. After Docker or Lima work, prune and trim the VM disk. Run heavy builds one at a time.
- **WORK-5. No commits or pushes without an instruction.** Neither agents nor tools commit, push, tag, rename or change the visibility of a repository unless the maintainer asked for that action, or `AGENTS.local.md` on that machine grants a standing permission for that repository (which never covers renaming, deleting or changing visibility).
- **WORK-6. Decisions and questions are written down.** A decision taken without the maintainer goes to `docs/DECISIONS.md`, numbered and dated, with its reason; what only the maintainer can decide goes to `docs/QUESTIONS.md`, each question with a recommended answer. An answered question moves to `docs/DECISIONS.md`.
- **WORK-7. Bounded parallel work.** At most three agents work on one task at a time; independent repositories may each have their own three.

## MOD: modules and contracts

- **MOD-1. Contracts.** A capability another part of the system plugs into is a contract: a Go package holding only interfaces, the types in their signatures, its errors and pure validation helpers. No I/O, no SDK types. Its conformance suite lives in a sibling package `<contract>test` (or `conformance`) exposing `Run(t, factory)`. In TypeScript, generated OpenAPI types and the props of kit components are the contracts.
- **MOD-2. Implementations.** An implementation lives in a subpackage named for what it uses (`devices/docker`, `store/memory`), imports its contract and libraries, never another implementation; tests and `cmd/` are excepted.
- **MOD-3. Libraries are pure.** A Go package that is neither contract nor implementation does no I/O and holds no mutable package state: no `time.Now`, `os.Getenv`, global `math/rand`, sockets or files. Clocks and randomness are injected. The only package state allowed is `//go:embed` data and its `sync.OnceValue` parse. Kit components are dumb: no fetch, router, global store, data-owning timer, and no `Date.now()` or `Math.random()` during render.
- **MOD-4. Composition roots pick.** `cmd/*` and one explicit wiring package per binary choose implementations; everything else receives interfaces and never asks which implementation it got. In TypeScript the app is the root; a kit never imports an app.
- **MOD-5. Interfaces that block take a context.** Interface methods that may block take `context.Context` first; implementations are safe for concurrent use unless the contract says otherwise. CPU-bound helpers stay synchronous.
- **MOD-6. Nothing leaks.** No type of a third-party library, SDK or driver (`*sql.DB`, Docker or minio types) crosses a contract boundary, including inside errors: implementations never wrap third-party errors with `%w` across it, so `errors.As` cannot reach them. Kit components may extend native and Radix props (the shadcn pattern).
- **MOD-7. One set of errors per contract, no exits in libraries.** Each contract has one set of errors (sentinels or a typed error with a kind) whose messages carry no content (SEC-3). `os.Exit`, `log.Fatal*` and `panic` on input appear only in `cmd/` and tests.
- **MOD-8. Guarantees, not mechanics.** What a package or component guarantees (ordering, idempotency, limits, deadlines, concurrency, behaviour on missing data or failure) is written in its `README.md` (DOC-1), not in doc comments; code comments stay rare (STYLE-2).
- **MOD-9. Shared code changes with its consumers.** Nothing is published and no version is promised: a change to a contract, package or component another popcan repository uses updates that consumer in the same piece of work (its `go.mod` pin, vendored copy or sibling pin). No deprecation shims.
- **MOD-10. One implementation of each thing.** Before writing a function, check whether this or a sibling repository already owns it; use theirs by dependency, never by copy. Once the kit owns a component, no app grows its own.
- **MOD-11. Generic layers stay generic.** A package meant for several consumers names none of them and knows nothing of their domain; product patterns live in their own package.
- **MOD-12. Small modules.** A Go package or a TypeScript workspace package has one job.
- **MOD-13. Bounded resources.** Every cache, queue, channel, ring, list and upload has a configured cap; nothing grows with traffic or input size. Long lists in the kit take paging or virtualization props.
- **MOD-14. Deterministic outputs.** Output that is stored, compared, signed or shown as a decision is equal for equal input, in the same order: Go map order, locale, clock and goroutine scheduling never reach it.

## DOC: documentation

- **DOC-1. A README per module.** Every Go package directory with code and every TypeScript workspace package has a `README.md` beside it: what it does and what it guarantees; for a contract, what an implementation must do and how to run its suite; for an implementation, its configuration, limits and quirks. A kit component's story is its per-component documentation; the package README lists its exports. **Checks:** `MOD-DOCS`.
- **DOC-2. Docs change with the code.** A change to behaviour, configuration or an API updates its docs in the same change. Docs that disagree with the code are a bug.
- **DOC-3. Repository documents.** Every repository has `README.md`, `AGENTS.md` (AGT-2), `CLAUDE.md` (AGT-3), `docs/PLAN.md`, `docs/ARCHITECTURE.md`, `docs/DECISIONS.md` and `docs/QUESTIONS.md`, with upper-case names. The status line in `AGENTS.md` says what exists and what does not.
- **DOC-4. Claims are tested.** Every security or privacy property a document claims has a test that tries to break it (TEST-5); a claim without one is a bug.

## TEST: tests

- **TEST-1. No change without tests.** Every change ships its tests in the same change: every Go package with code has a `_test.go`, every TypeScript package a `*.test.ts(x)`, every kit component a story. **Checks:** `TEST-PRESENT`, `UI-STORIES`.
- **TEST-2. Tests sit next to the code.** Go tests are table-driven `_test.go` files beside the code with fixtures in `testdata/`; anything that parses, validates, orders or merges gets a fuzz target or property test. TypeScript tests run with `bun test` beside the code. Kit stories cover long, short and empty text, many and zero items, loading, error, disabled and right-to-left.
- **TEST-3. No network, no wall clock.** Tests never reach beyond loopback: `httptest`, fakes and in-process servers. No `time.Sleep` where a clock can be injected; bun fake timers in TypeScript. Tests against real third-party services sit behind `//go:build network` and run with `make network`.
- **TEST-4. Conformance suites.** Every contract ships its suite in `<contract>test`, and every implementation's tests call it. Security properties (strangers, replay, hostile and oversized input) belong in the suite, not in one implementation.
- **TEST-5. Attack tests at every break-in point.** Wherever an attacker can push, a test writes the attack down. Break-in points in popcan include the agent proxy and its allowlist; OAuth, PKCE, refresh rotation and token capabilities; owner approvals; everything a device or app produces (screen text, UI tree, WebView DOM, logcat, traffic, APK metadata); script hosts and sanitizers; uploads; signed requests between nodes. Typical attacks: forged, replayed, reordered, expired, truncated, oversized and malformed input; a revoked or wrong sender; cross-origin requests; every limit hit at once. In the kit: hostile strings rendered (bidi controls, giant, control characters) and no HTML injection.
- **TEST-6. Regression test before the fix.** Every bug gets a test written before the fix and shown to fail on the old code. A failing fuzz input is committed under `testdata/fuzz/`.
- **TEST-7. Fuzz targets for every decoder.** Every function that decodes untrusted input has a `func FuzzX(f *testing.F)` beside it. `go test` replays the seeds on every check; CI fuzzes every target nightly through `scripts/fuzz.sh`. **Checks:** `TEST-FUZZ`, `SHARED-SCRIPTS`.
- **TEST-8. Load tests where it matters.** Where throughput or contention matter, `Benchmark*` functions and `//go:build load` tests state the numbers they expect and run with `make load`.
- **TEST-9. Real servers only in local containers.** Integration tests against real servers, Android images included, run only in containers or a Lima VM on the local machine (`//go:build it`, `make it`).
- **TEST-10. Platform code is tested on its platform.** Linux-only code (container providers, Android images) is tested on Linux, in a container or VM; every Go repository compile-checks `GOOS=linux GOARCH=amd64` and `arm64`.
- **TEST-11. Golden files and generated artifacts.** Rendered output (configs, specs, reports) is covered by golden files in `testdata/` updated with `go test ./... -update`. The kit has no browser visual tests; markup snapshots, when needed, render with `react-dom/server` in `bun test`.

## SEC: security and data

- **SEC-1. No unsafe code.** No `import "unsafe"`, no cgo (`import "C"`), no `//go:linkname`; no `dangerouslySetInnerHTML`, `eval`, `new Function`, `innerHTML`/`outerHTML` assignment, `insertAdjacentHTML` or `document.write`. The only exception is a file listed in `unsafe-allowlist.txt` (EXC-2) whose module README explains why. **Checks:** `SEC-UNSAFE`.
- **SEC-2. Untrusted content is parsed behind a declared boundary.** Content from devices and apps (screen text, UI tree, WebView DOM, logcat, traffic bodies, APK and manifest metadata, uploads, QR images) and model or agent output is untrusted. It is parsed only in packages the repository's `AGENTS.md` names as that boundary, with caps, and never trusted for anything beyond display.
- **SEC-3. Never log content or secrets.** Logs, metrics, traces, errors and test failure messages carry ids, counts, timings and shapes. Never screen or message content, names, addresses, codes, passwords, keys, tokens or recovery phrases.
- **SEC-4. No real data.** Tests, fixtures and docs use invented content and the reserved names `example.com`, `example.org`, `example.net`, `*.example` and `*.test`. No real domain, hostname, IP address or port of the maintainer's infrastructure enters a tracked file or a commit message; `popcan.app`, the product's public domain, may appear.
- **SEC-5. Dependencies are reviewed.** A new dependency is justified in the change. Go: `go mod verify` and `govulncheck ./...` run in CI; no committed `go.work`, no local-path `replace`. TypeScript: exact versions (`bunfig.toml` `exact = true`), a frozen `bun.lock`, install scripts off unless listed in `trustedDependencies`. Images are distribution, so licences matter (LIC-5).
- **SEC-6. Check, then commit.** A counter, lease, fence, refresh token or approval is recorded only after every check on the request passed, including who the caller expects the sender to be.
- **SEC-7. Versioned, signed wire formats.** Every wire format that crosses a trust boundary between machines carries a version and a context-bound signature. Local channels (a unix socket to a provider) are authenticated and versioned.
- **SEC-8. Trust before privilege.** Nothing an untrusted party writes freely (app labels, package names, screen text, headers, model output) raises a privilege or unblocks anything. Only authenticated signals do.
- **SEC-9. Precision over recall for security.** A security decision (an app block, a risky step, an approval) is granted only when every rule holds; when in doubt the answer is no.
- **SEC-10. Hostile input never crashes.** Code that reads untrusted input never panics on it and never fails as a whole; each run, analyzer or script goroutine is isolated with `recover` at its edge.
- **SEC-11. Linear-time matching.** Untrusted text is matched with Go's RE2 `regexp` or hand-written scanners with caps; never a backtracking engine. In TypeScript, untrusted text is never matched against a pattern built from data, and reviewed patterns avoid nested quantifiers.
- **SEC-12. Model output never steers.** Output of a language model, from MCP clients, the built-in agent or scripts, is untrusted display text. It never approves a risky step, unblocks an app, grants a capability or feeds a security decision. External models need the owner's explicit, revocable consent.
- **SEC-13. Least privilege at the edges.** The web panel holds no secrets; `docker.sock` is mounted only where a provider needs it; agent containers stay on internal networks. Commands that reach devices or hosts are closed vocabularies with parameters from catalogs, never free-form strings.
- **SEC-14. No secrets in repositories.** Keys, tokens and passwords never enter a repository, a fixture or a log, test values included when they could work anywhere real. Configuration references secrets (`env:`, `file:`), never inlines them.

## LIC: licensing and dependency direction

- **LIC-1. The registry decides visibility.** Every repository has an entry in formula's `registry.toml` with its `visibility` (`private` or `public`) and, when public, its `license`: `Apache-2.0`, or `LicenseRef-PolyForm-Shield-1.0.0` for the PolyForm Shield License 1.0.0, which is not on the SPDX licence list. **Checks:** `CFG-INVALID`.
- **LIC-2. Licence files match the visibility.** A private repository carries no licence file (`LICENSE*`, `COPYING*`) and every `package.json` says `"license": "UNLICENSED"`. A public repository carries `LICENSE` with the byte-exact official text of the registry's licence, written by `formula sync`; a public image repository also carries `NOTICE` (LIC-5). Its `package.json` files say `"Apache-2.0"`, or `"SEE LICENSE IN LICENSE"` under PolyForm Shield; SPDX tags and image labels use the registry's value, next to the licences of third-party parts. A PolyForm Shield repository also carries `LICENSES/Apache-2.0.txt` for the Apache-licensed material in it, and `NOTICE` with these two plain-text lines, one directly below the other:

  ```text
  Required Notice: Copyright 2026 Jonas Danila (https://popcan.app)
  Licensor Line of Business: Popcan virtual and cloud device platform (https://popcan.app)
  ```

  Its documents call it "source available", never "open source", and say in plain words what that means: free to use, at home and at work, to change and to share; not for providing a product that competes with Popcan, even a free one; the licence text governs. **Checks:** `LIC-FILES`.
- **LIC-3. Nothing is published.** Every `package.json` is `"private": true` with no `publishConfig`; no workflow runs `npm publish`, `bun publish` or `npm pack`. Go modules are fetched from git at a commit; that is a pin, not a release. Only container images leave the organisation, from CI (REL-2). Private Go modules need `GOPRIVATE=github.com/popcan-app/*`. **Checks:** `PKG-PRIVATE`.
- **LIC-4. Dependencies follow the registry.** A dependency on a sibling (a `go.mod` `require` or `replace` of `github.com/popcan-app/<name>`; a `package.json` `file:`, `link:`, `portal:` or relative path into `../<name>`, or a git source in `popcan-app/<name>`) is allowed only when the registry lists `<name>` in this repository's `deps`. The graph has no cycles; a retired repository is never a dependency; a path that leaves the workspace or a bare `link:<package>` is never allowed. **Checks:** `DEP-DIRECTION`.
- **LIC-5. Third-party code and data.** Code, data, fonts and binaries from elsewhere enter only under a licence the repository's distribution can carry, recorded where they are used, with attribution in `NOTICE`; for images also inside the image (IMG-6). It keeps its own licence and notices: the repository's licence covers only what its rights holder owns, and no file, label or document claims it over anything else. Where Apache-2.0 material is included, the Apache text stays with it. Never read, copy or translate code under a licence the distribution cannot carry.
- **LIC-6. Outside contributors accept the CLA.** Every public repository carries `CLA.md` and `CONTRIBUTING.md`, written by `formula sync`. The agreement is a licence grant, not a transfer of copyright. A contributor accepts it by adding `cla/<login>.md` in their own first pull request, so the acceptance stays in git history; a job on `pull_request` with `contents: read` runs `scripts/check-cla.sh` and fails without it. Members of the organization and Dependabot need none. The job uses no bot, secret, write token or `pull_request_target`. Acceptance files are never changed or removed by somebody else. **Checks:** `LIC-CLA`, `SHARED-SCRIPTS`.

## STYLE: style and layout

- **STYLE-1. English.** Every tracked file is in English: code, comments, docs, commit messages, fixtures. Conversation with the maintainer follows `AGENTS.local.md`.
- **STYLE-2. Comments are rare.** Write self-explanatory code. A comment explains only what a reader cannot infer: a workaround for a named upstream bug, a protocol quirk. The why of a design belongs in `docs/DECISIONS.md`; guarantees belong in the README (MOD-8).
- **STYLE-3. Commit messages and PR titles.** One line in Conventional Commits form with the module as scope (`feat(check): ...`, `fix(ui): ...`). No body, no footers: no `Co-Authored-By`, no generated-by lines, no `Closes`/`Fixes` references. A pull request description stays empty; the title is the whole message.
- **STYLE-4. Names.** Go modules are `github.com/popcan-app/<repo>`; package directories are short and lowercase. TypeScript packages are `@popcan/<name>`, always private; directories drop the scope (`packages/ui` is `@popcan/ui`). Images are `ghcr.io/popcan-app/<name>`.
- **STYLE-5. Layout.** Go: `cmd/*` for binaries (the composition roots), `internal/*` for everything no sibling imports, top-level packages only for what siblings import, `testdata/` beside the code. TypeScript: `packages/*` for libraries, `apps/*` for applications and Storybook. `images/` for Dockerfiles, `scripts/` for scripts, `docs/` for repository documents.
- **STYLE-6. Workspace dependencies.** Go: one `go.mod` per repository unless a decision says otherwise; `go.work` and `go.work.sum` are listed in `.gitignore` and never committed (`make work` writes one for local development, CI sets `GOWORK=off`); no `replace` points at a local path. TypeScript: one Bun workspace per repository, third-party versions declared once at the root (catalogs or the root manifest), members use `catalog:` or `workspace:*`. **Checks:** `GO-WORK`.
- **STYLE-7. Lints stay on.** `.golangci.yml`, `.oxlintrc.json`, `.oxfmtrc.json` and `tsconfig` start from formula's templates and keep their baseline: gofumpt and goimports, errorlint, modernize, forbidigo, nolintlint with explanations; TypeScript `strict` and `noUncheckedIndexedAccess`; oxlint correctness at error with the React hooks rules. No `//nolint` without a reason, no file-wide `oxlint-disable`, no `@ts-ignore`. Only generated paths (`components/ui` written by the shadcn CLI, generated API types), build output (`storybook-static/`) and files formula or the package manager write (`docs/RULES.md`, `CLA.md`, `CONTRIBUTING.md`, `bun.lock`) or contributors copy (`cla/`) are ignored; a rule may be turned off for named files through an `overrides` entry, never for the whole tree.

## GEN: generated code

- **GEN-1. Generated code is committed and fresh.** Generated files (OpenAPI documents and types, sqlc queries, vendored copies of sibling code) are committed, regenerated by a `make` target, and `make check` fails when regenerating changes them (`git diff --exit-code` over those paths).
- **GEN-2. Generated code is never edited by hand.** A fix to generated code is a fix to its source or generator; vendored copies change only through their script.

## DB: databases

- **DB-1. Migrations are append-only.** A migration that has been pushed is never edited; a schema change is a new migration that carries existing data over.
- **DB-2. Every feature works on a fresh database.** Every feature works with an in-memory or empty database; data whose loss would lock the owner out is documented where it lives and how it is backed up.

## IMG: images

These rules apply to every Dockerfile, and fully to repositories whose `stack` is `image` (such as redroid, Popcan's own Android images).

- **IMG-1. Everything a build pulls is pinned.** Every `FROM` names an image by digest (`name:tag@sha256:<64 hex>`), directly or through an `ARG` default; `scratch` and earlier stages need none. Every downloaded artifact (APKs, system images, toolchains, archives) is pinned by version and SHA-256 and verified in the build with `sha256sum -c`; a bump changes the version and every checksum together. **Checks:** `IMG-PIN`.
- **IMG-2. Non-root where possible.** The final stage runs as a non-root `USER`; an image that cannot (an Android system image runs its own init as root) allows `IMG-ROOT` with the reason. **Checks:** `IMG-ROOT`.
- **IMG-3. Downloads are guarded.** A downloaded APK or binary is checked for what it claims before it is installed: package name, signing certificate digest, target ABI, and for system APKs that native libraries are stored uncompressed. A guard that fails fails the build.
- **IMG-4. Both architectures.** Images build for `linux/amd64` and `linux/arm64`, each with the artifact for its own architecture. Heavy work runs on the build platform or a native runner, never under emulation when it can be avoided.
- **IMG-5. Removals shrink the image.** Deleting files in a later layer does not shrink what users download: removals happen in a prune stage that copies the root filesystem, deletes, and is copied whole into `FROM scratch`, repeating `ENTRYPOINT` and `CMD`. File capabilities and extended attributes are checked to survive the copy.
- **IMG-6. Licences travel with the image.** Every third-party component of an image (base image, AOSP and redroid parts, Chromium and WebView builds, Mesa, fonts) is listed with its licence in the repository's `NOTICE`, and the licence texts are inside the image.
- **IMG-7. Registry build cache.** CI caches image builds in the registry (`type=registry` next to the image, `mode=max`, `ignore-error=true`), not in the 10 GB GitHub Actions cache, and pull requests only read it.
- **IMG-8. Verified by booting.** An image change is verified by running it (a container or Lima VM on the local machine, TEST-9) and checking what changed: packages present or gone, the default browser and WebView provider, boot to home. Never by assumption.

## UI: components

These rules apply to the UI kit and to every app that renders it.

- **UI-1. Tokens only.** Colours, radii, shadows, spacing scales and motion durations come from `@popcan/tokens`. No raw hex, `rgb()`, `hsl()` or `oklch()` value and no Tailwind palette class (`bg-red-500`, `text-white`) outside the tokens package. **Checks:** `UI-TOKENS`.
- **UI-2. Dumb components.** A kit component renders its props: no data fetching, routing, global store or app knowledge (MOD-3, MOD-11). State that belongs to the app arrives as props and callbacks.
- **UI-3. Component shape.** One component family per kebab-case file; the root element carries `data-slot="<name>"` and passes `className` through `cn()`; native and Radix props pass through. `components/ui` is changed only by the shadcn CLI.
- **UI-4. Text and layout.** Long text and long words never break layout (`min-w-0`, `truncate` or wrapping chosen on purpose); logical utilities (`ps-`, `me-`, `start-`) keep right-to-left layouts correct; user text renders with `dir="auto"` or `<bdi>`; numbers that change use tabular figures.
- **UI-5. Interaction and accessibility.** Every interactive element is reachable and operable by keyboard, has a visible focus ring and an accessible name; disabled states say why when they can. Colour is never the only signal. Cursors follow the web: the pointer on every interactive element (links, buttons, tabs, selects, checkboxes, radios, `summary`, clickable rows and cards, labels of checkboxes and radios), the text cursor on text inputs, `not-allowed` on disabled controls.
- **UI-6. A story per component.** Every component file in a kit package has a sibling `<name>.stories.tsx` covering the states in TEST-2. **Checks:** `UI-STORIES`.
- **UI-7. React Compiler-era rules.** No `setState` inside effects, no ref access or impure calls during render; derive state during render or use `useEffectEvent`.
- **UI-8. Motion through shared primitives.** Animation uses the kit's motion primitives and tokens and respects `prefers-reduced-motion`.

## VERIFY: verification

- **VERIFY-1. UI is verified by types, lint, tests and reasoning.** Never by launching a headless browser, Chrome or Storybook to look at it, and never by screenshots. A running Storybook may be probed with `curl` of its `index.json`.
- **VERIFY-2. Say what was verified.** A change reports what was actually run (`make check`, a boot of an image, a test against a fake) and what was not; nothing is called verified by assumption.

## REL: releases and CI

- **REL-1. Signed and attested.** Every released image is built in CI with BuildKit provenance (`mode=max`) and an SBOM, signed keyless with `cosign sign` on its digest and given a build provenance attestation. Binaries get `SHA256SUMS`, a provenance attestation and `cosign sign-blob`.
- **REL-2. Only CI publishes.** Only GitHub Actions (environment `release`, `id-token: write`) pushes images to `ghcr.io/popcan-app/*` or creates releases; never a laptop. Nothing goes to a package registry (LIC-3).
- **REL-3. Hardened workflows.** Actions are pinned by full commit SHA with the version in a comment; workflows start from `permissions: {}` and grant each job only what it needs; checkouts use `persist-credentials: false`; a private sibling is checked out with that sibling's read-only deploy key, stored as the repository secret `<SIBLING>_DEPLOY_KEY` (for formula: `FORMULA_DEPLOY_KEY`) and passed as `ssh-key`; no personal access tokens. Private Go modules shared between repositories are not used yet; the first one needs a decision in `docs/DECISIONS.md` (a GitHub App token is the expected way).
- **REL-4. Siblings are pinned.** A workflow that checks out a sibling repository (formula itself, a kit) checks out the commit pinned in `siblings.toml` (`[siblings]`, one sorted `name = "<40-hex commit>"` per sibling): a step `id: siblings` runs `bash scripts/siblings-refs.sh >> "$GITHUB_OUTPUT"` right after the repository's own checkout, and every sibling checkout uses `ref: ${{ steps.siblings.outputs.<name> }}`. The nightly `23 2 * * *` schedule sets `SIBLINGS=head` so drift shows before the next bump. Go siblings are pinned by `go.mod` and `go.sum` and need no entry. **Checks:** `SHARED-SCRIPTS`.

## EXC: exceptions

- **EXC-1. Ask in formula.toml.** An exception to an automated check is an `[[allow]]` entry in the repository's `formula.toml` with `check` (the check id), `path` (repository-relative, `.` for the whole repository) and `reason`. It is reviewed like code. An entry that matches nothing is reported so stale exceptions do not pile up. **Checks:** `CFG-UNUSED-ALLOW`.
- **EXC-2. Unsafe has its own list.** Unsafe code is allowed only through `unsafe-allowlist.txt` at the root (SEC-1), one repository-relative path per line, never through `[[allow]]`.
- **EXC-3. Unchecked rules.** A departure from a rule no check enforces is recorded with its reason in the repository's `docs/DECISIONS.md` and is visible in review.
- **EXC-4. Fuzzing opt-out.** A Go repository with no decoder of untrusted input may set `[checks] fuzz = false` in `formula.toml`, with the reason in `docs/DECISIONS.md`.
