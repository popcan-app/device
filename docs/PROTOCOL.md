# Device control protocol, version 1

The Popcan system app (`app.popcan.device`, `apps/device`) serves one local
protocol for everything the portal drives inside Android: the keyboard, the
biometric sensors, recents, the app list, the system contacts and
calendar, passkeys, notifications, email, SMS and dial requests, virtual displays and input, the camera and the microphone, the sound the device plays, sensors, location and device settings, per-app network routes, decryption windows and runtime CAs, app isolation, the clipboard, screen streams, shared storage, logs, app data, app control, installing and removing apps, and the UI tree of native screens and web pages alike, and the content of web pages. `cmd/devicectl` is a reference client.

## Transport

- Abstract unix socket `@popcan.device` inside Android's network
  namespace. Popcan's server reaches it, and every other socket in this
  document, from a sidecar container that shares that namespace (Podman
  `--network container:<android>`) and runs as uid 0: abstract sockets
  belong to the network namespace, so a plain `connect()` works. The
  image has no adbd.
- Only peers whose uid is root (0), shell (2000) or system (1000) are
  accepted; any other app's connection is closed at once. This is the
  channel's authentication (RULES SEC-7).
- Abstract names have no owner: an app could bind one while the system app
  restarts. A client that wants to be sure checks the server's uid with
  SO_PEERCRED before sending anything: `hello`'s `uid` is the system app's,
  stable for the life of the data volume, so Popcan reads it once on a
  fresh device and refuses any other server of `@popcan.device` and the
  side sockets afterwards (`proto.PeerDialer`, `devicectl -peer-uid`).
- The sidecar reaches the container network directly (other containers,
  the Popcan server): traffic to the subnets of every interface the
  container runtime created uses the main routing table, not Android's
  Wi-Fi, so no source address has to be bound, and replies from those
  interfaces' addresses leave through them.
- Container networks (feature `managementNetworks`): the uplink is the
  network that holds the container's default route; Android's Wi-Fi (or
  Ethernet) is NATed through it. Every other network is a management
  network: root, system, shell and the sidecar listen and answer there (a
  listener on `[::]:7300` is reachable at that interface's address), apps
  can't reach it or answer from it (see [App isolation](#app-isolation)),
  and Android's own networking never sees it. Popcan's server
  creates the container on an internal bridge for its sidecars and connects
  the uplink before starting it:

  ```sh
  podman network create --internal popcan-devices
  podman network create popcan-uplink
  podman create --name dev1 --network popcan-devices … ghcr.io/popcan-app/device:16 …
  podman network connect popcan-uplink dev1
  podman start dev1
  ```

  The engine numbers the interfaces in its own order (the uplink may be `eth0`
  or `eth1`), which doesn't matter. Connect the uplink before the start;
  a management network may also be connected while the device runs, and is
  guarded within 2 seconds. Without any uplink the device has no internet,
  and everything else works.
- UTF-8 JSON, one object per line (`\n`). Several clients may be connected;
  events go to all of them.

## Hello

The first line the server sends on every connection:

```json
{"event":"hello","data":{"protocol":"popcan.device","version":1,
 "features":["ime","biometric","recents","apps","contacts","calendar","passkeys","notifications","displays","input","compose","camera","microphone","sensors","location","device","ui","browser","net","packages","nfc","clipboard","isolation","screenshots","launchUri","uiWatchDisplays","screen","files","logs","appdata","appsControl","animations","mitmWindows","caCerts","web","peerUid","isolationSubnets","browserClosed","ready","managementNetworks","dnsSteering","contactsVisibility","contactsGuard","audioOut","appPermissions","appEnabled","appSizes","appAccess","packageExport","packageSigners","imeSuppress","deviceStorage","pendingChoices","guardedBinds","appColors","permissionPolicy","inputSettle","linkSelection","profiles","appFreeze","services","googleAccounts","store","packageUsers","storePage","appUsers","appFrozen","netHeld","autofill","a11yMode","uiBridge","dexopt","uiMoving","agentCalls","uiBrief","fileExpect","calendarAccounts","readingModes","screenFrames","calendarOccurrences","profileLogins","notificationUsers","browserSessions","webFetch","downloadsByApp","downloadsRetry","netLog","print","filesSaved","fileUsers","autofillSave","appClose","protectedWindows","appEnded"],
 "image":{"version":"16-0123456789abcdef0123456789abcdef01234567","android":"16","sdk":36},"uid":10026,"ready":false}}
```

- `protocol` is always `popcan.device`; `version` is the protocol version, an
  integer (1).
- `features` names what this device offers; `nfc` appears only when the
  image was built with NFC. The methods, events and sockets of each feature
  are listed with it below.
- `image.version` is the image the device runs: `16-<commit sha>` for the
  published images, `dev` for a local build (`POPCAN_VERSION` build
  argument). `image.android` and `image.sdk` are Android's release and API
  level. They are for display and bug reports; a client never decides what
  to call from them.
- `uid` is the system app's uid, which serves `@popcan.device` and every
  side socket; pin it on a fresh device (see [Transport](#transport)).
- `ready` tells whether the device has finished booting (see
  [Readiness](#readiness)).

A client checks `protocol` and `version` before sending anything (see
[Versioning](#versioning)).

## Readiness

The system app starts with Android's system server, so `@popcan.device`
answers a few seconds before boot completes. Until then Android hides every
app that isn't direct-boot aware: the app list is empty, an app can't be
found or launched, and contacts and calendar storage is locked. `ready`
(in `hello` and `DeviceState`) turns true once boot is complete, the user is
unlocked, and the system app has started all its parts, and stays true
until the system app restarts. The moment it turns true every connection
gets `device.ready`; a connection opened later sees `ready:true` in its
`hello`, never the event, and an event never comes before `hello`.

Calls that need a booted device wait for it instead of failing: `apps.*`,
`packages.*`, `store.*`, `contacts.*`, `calendar.*` and `display.launch` made before
`ready` are held until it, then answered as usual; one that is still held
after 60 seconds fails with `not_ready`. Replies on one connection come in
request order, so a held call also holds the calls sent after it on that
connection. Everything else answers at once. A client that wants no held
calls waits for `ready` first (`proto.Client.WaitReady`).

## Versioning

The protocol version changes only for an incompatible change; everything
else is a new feature flag.

- **New feature flag, same `version`:** a new method, event or socket; a new
  optional parameter whose default keeps the old behaviour; a new field in a
  result or event; a new value of a field this document marks as open (an
  error code, a `kind`, a `reason`). Each addition names the feature that
  brings it, and a feature, once shipped, keeps its name and meaning for the
  rest of that version.
- **New `version`:** removing or renaming a method, event, field, socket or
  feature; changing a field's type, unit or meaning; making an optional
  parameter required or changing its default; a different framing,
  transport or peer rule; a different error code for a failure that already
  had one.
- **Retiring a feature, same `version`:** a device may stop listing a
  feature together with everything it brings, because clients use it only
  while `hello` lists it, as with an image that never had it. The name is
  never used again in this version and the feature is listed below as
  retired.
- **Clients** ignore fields and events they don't know, use a method only
  when its feature is in `hello`, and refuse a `version` they don't support
  (close the connection without sending anything, report the device as
  incompatible). A device answers one `version`; there is no negotiation.
- **Devices** never send a field or event of a feature they don't list.

Retired features: `appImages` (`appdata.images` and `appdata.image`,
pictures in an app's caches; DECISIONS 109).

Features and what they bring, beyond the methods named after them:

| Feature | Brings |
|---|---|
| `clipboard` | `clipboard.*`, event `clipboard.changed` |
| `isolation` | `net.isolation.*`; app uids can't reach the listener ports or the container's network ([App isolation](#app-isolation)) |
| `screenshots` | `display.screenshot` of display 0, `format`, `quality` and `maxSide` |
| `launchUri` | `display.launch` with `uri`, `action` and `type` |
| `uiWatchDisplays` | `ui.watch {display}` and `ui.changed` coalesced per display |
| `screen` | `@popcan.screen`, `display.keyframe`, `display.streams` ([Screen streams](#screen-streams)) |
| `files` | `@popcan.files`, `files.*` ([Shared storage](#shared-storage)) |
| `logs` | `logs.read`, `@popcan.logs` ([Logs](#logs)) |
| `appdata` | `appdata.*`, `@popcan.appdata`, event `appdata.audit` ([App data](#app-data)) |
| `appsControl` | `apps.launch`, `apps.stop`, `apps.clearData`, `apps.clearCache`, `apps.running`, `running` in `apps.list` ([App control](#app-control)) |
| `appFreeze` | `apps.freeze`: freezes or thaws an app's processes with the kernel's cgroup freezer ([App control](#app-control)) |
| `services` | `services.state`, `services.configure`, event `services.changed`: the image carries microG and Popcan Store, both off until the owner's word ([Bundled services](#bundled-services)) |
| `googleAccounts` | `accounts.google.*` ([Google accounts](#google-accounts)) |
| `store` | `store.*` and the events `store.progress`, `store.installed` and `store.failed`: apps from Google Play through Popcan Store ([Popcan Store](#popcan-store)) |
| `packageUsers` | `allUsers` in `packages.list`, `users` in its items, `user` in `packages.uninstall`: apps that only a clone profile has ([Checks and install](#checks-and-install)) |
| `storePage` | `store.reviews`, the page keys of `StoreApp` (`downloads`, `downloadCount`, `ads`, `inAppPurchases`, `ageRating`, `stars`, `contact`, `privacyPolicy`, `permissions`, `dataSafety`): the installed Popcan Store is 0.2.0 or later ([Looking up](#looking-up)) |
| `appUsers` | `user` in `apps.list`, `apps.icon`, `apps.colors`, `apps.permissions`, `apps.permissions.set`, `apps.access`, `apps.access.set`, `apps.sizes`, `apps.enabled.set`, `packages.export` and the export header; `users` in `PermissionPolicy`, `user` in `permissions.reconciled`, `disabledUsers` in `packages.list`, `user` in `display.launch` with `uri`; `not_found` instead of `internal` from `apps.permissions` for an app that isn't installed ([Profiles](#profiles)) |
| `netHeld` | `held` in `NetState`: system apps that fetch for other apps and get no network now ([Network routes](#network-routes)) |
| `downloadsRetry` | `net.downloads.retry`, and downloads that wait start again by themselves when their app becomes direct ([Network routes](#network-routes)) |
| `netLog` | `net.log` ([Network routes](#network-routes)) |
| `downloadsByApp` | a `DownloadManager` download has the asking app as the owner of its connections and lookups and takes that app's route ([Network routes](#network-routes)) |
| `appFrozen` | `frozen` in `apps.running` ([App control](#app-control)) |
| `appClose` | `apps.close` ([Closing an app](#closing-an-app)) |
| `profiles` | `profiles.*` and optional `user` on `apps.*`, `display.launch`, `tasks.list`, `clipboard.*`, `location.*`, `net.*`, `appdata.*` for Android clone profiles ([App control](#app-control)) |
| `animations` | `device.animations`, `animations` in `DeviceState` |
| `mitmWindows` | `net.mitm.window`, `decrypt` and `mitmUntil` in `net.apps.set`, the decryption fields of `NetState` and `net.owner` ([Decryption windows](#decryption-windows)) |
| `caCerts` | `ca.*` ([Runtime CAs](#runtime-cas)) |
| `web` | `web.*` ([Web content](#web-content)) |
| `autofill` | `autofill.*` and the events `autofill.query`, `autofill.get`, `autofill.done` and `autofill.cancel`: the device is the autofill provider, the portal keeps the credentials; listed only once the system `AutofillService` is active ([Autofill](#autofill)) |
| `peerUid` | `uid` in `hello`, to pin the server of every socket ([Transport](#transport)) |
| `isolationSubnets` | `subnets` in `net.isolation.set`, `extraSubnets` in `Isolation`, `169.254.0.0/16` guarded ([App isolation](#app-isolation)) |
| `browserClosed` | event `browser.closed` ([Browser per display](#browser-per-display)) |
| `ready` | `ready` in `hello` and `DeviceState`, event `device.ready`, calls held until the device is ready instead of answering from a half-booted one ([Readiness](#readiness)) |
| `managementNetworks` | container networks besides the uplink carry the sidecar's ports for root, system and shell and are guarded from apps, including ones connected later ([Transport](#transport)) |
| `dnsSteering` | `net.dns.set`, `dns` in `net.apps.set`, `NetState` and `net.owner`, `available.dns`: DNS sent to a sidecar's listener without the rest of the traffic ([DNS steering](#dns-steering)) |
| `contactsVisibility` | `contacts.visibility.*`, `groups` in `Contact` ([Contacts visibility](#contacts-visibility)) |
| `audioOut` | `@popcan.audio`: the sound every app plays, as PCM or Opus ([Sound output](#sound-output)) |
| `contactsGuard` | apps with a rule write only contacts they see, groups and their counts hidden from them, `created` and `forgetCreated` in `contacts.visibility.*`, `createdBy` in pulled contacts ([Contacts visibility](#contacts-visibility)) |
| `appPermissions` | `apps.permissions`, `apps.permissions.set` ([App settings](#app-settings)) |
| `appEnabled` | `apps.enabled.set`; `packages.list` lists disabled apps too ([App settings](#app-settings)) |
| `appSizes` | `apps.sizes` ([App settings](#app-settings)) |
| `appColors` | `apps.colors` ([App colours](#app-colours)) |
| `appAccess` | `apps.access`, `apps.access.set` ([App settings](#app-settings)) |
| `packageExport` | `packages.export` and `{"op":"export"}` on `@popcan.packages` ([Export](#export)) |
| `packageSigners` | `signers` and `signerLineage` in `packages.list` items and `PackageInfo` ([Export](#export)) |
| `imeSuppress` | `ime.suppress`, `suppressed` in `ime.state` ([App settings](#app-settings)) |
| `deviceStorage` | `device.storage` ([App settings](#app-settings)) |
| `pendingChoices` | `net.apps.set` takes packages that aren't installed, `newApps` in `NetState`, a package joining a shared uid keeps the stricter choice, apps are steered from their first packet, and the rest of the fail-closed rules of [Network routes](#network-routes): connections of a moved app are closed, protocols a route can't carry are refused |
| `guardedBinds` | `binds` in `Isolation`: apps can't bind the guarded ports ([App isolation](#app-isolation)) |
| `permissionPolicy` | `permissions.policy.get`, `permissions.policy.set`, the `permissions.reconciled` event, `origin`, `refused` and the `activity` and `sensors` groups in `AppPermissions`, `default` in `apps.permissions.set`, `exactAlarm`, `hibernation`, `fullScreen` and `allFiles` in `AppAccess` ([Permission policy](#permission-policy)) |
| `linkSelection` | `links`, `domains`, `selectedDomains` and `takenDomains` in `AppAccess`, `links` in `apps.access.set` ([App settings](#app-settings)) |
| `a11yMode` | `a11y.state`, `a11y.set`, event `a11y.changed` ([Reading the screen](#reading-the-screen)) |
| `uiBridge` | `ui.subscribe`, `ui.global`, the events `ui.snapshot`, `ui.delta`, `ui.announce`, `ui.focus`, `ui.scrolled` and `ui.paneTitle`, `nodeId` and `display` on every `Node`, the node semantics (`actions`, `customActions`, `stateDescription`, `heading`, `collection`, `range`, `expanded`, `checkedState`, …), `nodeId` in `ui.act` and `ui.capture`, the `ui.act` actions after `showOnScreen`, and password values left out of the tree ([UI bridge](#ui-bridge)) |
| `dexopt` | `packages.dexopt`, `packages.dexopt.state`, `packages.dexopt.cancel`: Android's background compilation of apps on request ([App compilation](#app-compilation)) |
| `inputSettle` | the first touch of `input.tap`, `input.swipe` and `input.touch` called with `wait` true waits up to 1 s while a removed window of the display's top app is still in the way, a gesture whose window of that app was closing (after Back or Escape, or a refused first touch) and went away under it is sent again, and a touch Android drops as untrusted ends in `rejected` with `obscured` ([Virtual displays and input](#virtual-displays-and-input)) |
| `uiMoving` | `moving` in the answers of `ui.tree`, `ui.find`, `ui.wait` and `ui.scrollTo`: the positions are of something that was scrolling ([UI tree](#ui-tree)) |
| `agentCalls` | `as:"agent"` in a request, the error `excluded`, and `sensitive` in `Node` ([Calls of agents](#calls-of-agents)) |
| `uiBrief` | `brief` in `ui.tree` ([UI tree](#ui-tree)) |
| `readingModes` | `mode` of `a11y.set` is `hidden`, `visible` or `off`, the error `reading_off`, and `excludePackages` holds for the owner's reads too ([Reading the screen](#reading-the-screen)) |
| `fileExpect` | `expect` in a write on `@popcan.files` ([Shared storage](#shared-storage)) |
| `print` | printing makes a PDF in `Download` ([Printing](#printing)) |
| `filesSaved` | `files.recent`, event `files.saved` ([Saved files](#saved-files)) |
| `fileUsers` | `user` in `files.*` and on `@popcan.files` ([Shared storage](#shared-storage)) |
| `calendarAccounts` | `calendar.accounts`, `calendar.events` ([Calendars of all accounts](#calendars-of-all-accounts)) |
| `screenFrames` | `framing` in a request on `@popcan.screen` and `{"bitRate":n}` while it streams ([Screen streams](#screen-streams)) |
| `calendarOccurrences` | `originalId` and `originalStart` in `calendar.events` ([Calendars of all accounts](#calendars-of-all-accounts)) |
| `profileLogins` | autofill and passkeys in clone profiles, `users` in `passkeys.sync` and `androidUser` in `passkey.create` and `passkey.get` ([Passkeys](#passkeys), [Autofill](#autofill)) |
| `autofillSave` | `save` in `autofill.offer`, `autofill.take` and the event `autofill.save`: a login typed on the phone goes to the portal; listed with `autofill` ([Autofill](#autofill)) |
| `notificationUsers` | `user` in `Notification`, `notification.removed` and every `notifications.*` call that names one, and `notifications.dismiss {all:true}` for one user ([Notifications](#notifications)) |
| `browserSessions` | `session` in `browser.open`, `browser.opened` and `Page`, `browser.sessions.*`: one session for every display, and separate ones by name ([Browser sessions](#browser-sessions)) |
| `protectedWindows` | windows with `FLAG_SECURE` show in streams, `display.screenshot` and `ui.capture`; without it they are black there ([Screen streams](#screen-streams)) |
| `appEnded` | the events `apps.started` and `apps.ended`: how the start of an app went ([Starts of apps](#starts-of-apps)) |
| `webFetch` | `web.fetch`; only when the installed browser can ([Requests without a page](#requests-without-a-page)) |

## Requests and replies

```json
{"id":7,"method":"ime.commit","params":{"text":"привет"}}
{"id":7,"ok":true,"result":{}}
{"id":8,"ok":false,"error":{"code":"no_editor","message":"no text field has focus"}}
```

`id` is any JSON value and is echoed back; replies to one connection come in
request order. `params` may be omitted. Error codes: `bad_request` (not a
JSON object), `unknown_method`, `bad_params`, `no_editor`, `rejected` (the
editor refused the call; for `input.*`, nothing on the display took the event, with `obscured` when Android dropped a touch as untrusted), `timeout`, `nothing_pending`, `hal_unavailable`,
`enroll_failed`, `remove_failed`, `not_found`, `too_many_windows` ([Browser per display](#browser-per-display)), `not_ready` (a display with no frame yet, a call held for
[readiness](#readiness) for 60 seconds, contacts and calendar when their sync account couldn't be set up, an NFC reader Android hasn't selected), `busy`, `helper_unavailable` (popcan-net is not connected, popcan-web is not running), `disabled`, `unreachable`, `devtools`, `too_large` (see [Web content](#web-content)), `unsupported` (the kernel can't steer), `internal`, the codes only `store.*` gives ([Popcan Store](#store-errors)), and the install failures of [Packages](#packages) (`invalid`, `incompatible`, `signature`, `downgrade`, `conflict`, `storage`, `blocked`, `unsupported`, `aborted`, `failed`), `excluded` and `reading_off` ([Reading the screen](#reading-the-screen)). Messages are for logs only and
may change.

## Methods

| Method | Params | Result |
|---|---|---|
| `ping` | | `{version}` |
| `ime.state` | | `{active, shown, editor?, insetPx, suppressed, density}` |
| `ime.setInset` | `{px}` or `{dp}` | `{insetPx}`: height the keyboard reserves, kept across restarts; 0 by default |
| `ime.commit` | `{text, cursor?=1}` | `InputConnection.commitText` |
| `ime.compose` | `{text, cursor?=1}` | `setComposingText` |
| `ime.finishCompose` | | `finishComposingText` |
| `ime.delete` | `{before?=1, after?=0}` | `deleteSurroundingTextInCodePoints` |
| `ime.select` | `{start, end?=start}` | `setSelection` |
| `ime.key` | `{code, meta?=0, action?="press"\|"down"\|"up", repeat?=1}` | `KeyEvent` keycodes through `sendKeyEvent` |
| `ime.action` | `{action?}` | `performEditorAction`, the editor's own action by default |
| `ime.text` | `{max?=4096}` | `{text, selectionStart, selectionEnd}` or `{before, after}` |
| `ime.hide` | | hides the keyboard |
| `biometric.status` | | `{fingerprint, face}`, each `{connected, hardware, enrolled:[ids], pending?}` |
| `biometric.enroll` | `{modality?="fingerprint"\|"face", user?=0}` | the modality's status after enrolment |
| `biometric.remove` | `{modality?, user?=0}` | removes every template of the user |
| `biometric.respond` | `{result:"match"\|"no_match", modality?}` | `{modality, answered}`: answers the waiting authentication |
| `recents.show` | | opens the recents screen |
| `apps.list` | `{includeHidden?=false, user?=0}` | `{apps:[{package, activity, label, system, hidden?, running?}], user?}`: launchable activities of the user's enabled apps, without Settings and Contacts unless `includeHidden` |
| `apps.icon` | `{package, user?=0}` | `{package, png, user?}`: the launcher icon, 192 px, base64 |
| `apps.colors` | `{package, user?=0}` | `{package, primary?, accent?, background?, user?}`: colours the app declares, `#rrggbb` ([App colours](#app-colours)) |
| `contacts.push` | `{contacts:[Contact]}` | `{upserted, deleted, items:[{id, localId}\|{id, deleted}]}` |
| `contacts.pull` | `{limit?=100}` | `{changes:[Change], more}` |
| `contacts.ack` | `{items:[{localId, localVersion, id?, version?}]}` | `{acked, stale:[localId]}` |
| `contacts.list` | `{offset?=0, limit?=100}` | `{contacts:[{localId, id?, version?, contact}], total}` |
| `contacts.reset` | | `{deleted}`: removes every Popcan contact and group |
| `contacts.visibility.set` | `{package, mode:"all"\|"none"\|"some", contacts?:[id], groups?:[label], forgetCreated?=false}` | `Visibility`: which contacts an app can read and write; `all` removes the rule |
| `contacts.visibility.list` | | `{apps:[Visibility], ready}`: every app with a rule |
| `calendar.pushCalendars` | `{calendars:[{id, name, color?="#RRGGBB", timezone?, visible?=true, readOnly?=false, deleted?}]}` | `{items:[{id, localId}\|{id, deleted}]}` |
| `calendar.calendars` | | `{calendars:[{localId, id, name, color, timezone, visible, readOnly}]}` |
| `calendar.push` | `{events:[Event]}` | `{upserted, deleted, items}` |
| `calendar.pull` | `{limit?=100}` | `{changes:[Change], more}` |
| `calendar.ack` | `{items:[{localId, localVersion, id?, version?}]}` | `{acked, stale:[localId]}` |
| `calendar.list` | `{offset?=0, limit?=100}` | `{events:[{localId, id?, version?, event}], total}` |
| `calendar.accounts` | | `{calendars:[{localId, account, accountType, name, color, timezone, visible, readOnly, synced}], truncated}`: every calendar on the phone ([Calendars of all accounts](#calendars-of-all-accounts)) |
| `calendar.events` | `{calendar, after?=0, limit?=100}` | `{events:[{localId, event}], more}`: the events of one of them |
| `calendar.reset` | | `{deleted}`: removes the Popcan calendars and their events |
| `notifications.list` | | `{notifications:[Notification]}`: everything posted now |
| `notifications.icon` | `{key, user?=0, which?="small"\|"large"\|"picture"\|"app"}` | `{key, user?, which, png}`: at most 512 px, base64 |
| `notifications.open` | `{key, user?=0}` | sends the content intent, as a tap on the notification; auto-cancel notifications go away |
| `notifications.action` | `{key, user?=0, index, inputs?:{resultKey: text}}` | sends action `index`; `inputs` answers its remote inputs (inline reply) |
| `notifications.dismiss` | `{key, user?=0}` or `{all:true, user?=0}` | as a swipe; ongoing ones stay. `all` clears those of one user, and for an agent leaves those of apps kept from it |
| `notifications.snooze` | `{key, user?=0, ms}` | hides it for `ms`, then it is posted again |
| `notifications.settings` | `{hideOnDevice?}` | `{hideOnDevice, connected}`; `hideOnDevice` (default true) hides the shade, icons and heads-up on the device |
| `passkeys.sync` | `{passkeys:[{id, rpId, userName, userDisplayName?, userHandle, lastUsed?, users?}]}` | `{count}`: replaces the passkeys the device offers; no private keys; `users` are the only Android users a passkey is offered in, everywhere without it |
| `passkeys.list` | | `{passkeys:[…]}`: what the device offers now, with passkeys created since the last sync |
| `passkey.respond` | `{requestId, …}` | `{answered}`: answers `passkey.create` or `passkey.get` |
| `autofill.offer` | `{requestId, entries:[{id, label, username?}], save?}` | `{}`: the entries the device shows for an `autofill.query`; with `save` the phone may ask whether to keep what is typed; without a connected client it offers nothing |
| `autofill.respond` | `{requestId, username?, password?, otp?, error?}` | `{answered}`: answers `autofill.query`, `autofill.get` or `autofill.save`; `error` refuses it |
| `autofill.take` | `{requestId}` | `{username?, password}`: the login of an `autofill.save`, given once; `nothing_pending` afterwards |
| `autofill.fill` | `{display, entryId, user?=0}` | `{filled}`: fills a saved entry into the focused fields of the display's top app |
| `compose.list` | | `{requests:[ComposeRequest]}`: requests not answered yet, kept 10 minutes |
| `compose.attachment` | `{requestId, index}` | `{requestId, index, size, data}`: an attachment's bytes, base64 |
| `compose.respond` | `{requestId, result?="sent"\|"cancelled"}` | `{answered}`: returns the result to an app waiting for one and forgets the request |
| `display.create` | `{width?=1080, height?=2400, dpi?=420, name?, decorations?=false}` | `Display`: a new virtual display; at most 16 |
| `display.list` | | `{displays:[Display]}`: every display, Popcan's and Android's (0 is the main screen), except the mirrors of screen streams |
| `display.remove` | `{id}` | removes a Popcan display; its Chromium windows are closed and its activities are destroyed |
| `display.launch` | `{display, package, activity?, newTask?=false, url?}` | `{component}`: starts the app's launcher activity (or `activity`) on the display; `newTask` opens another instance even if the app runs elsewhere. For `org.chromium.chrome` it opens the display's Chromium window (see `browser.open`) at `url` |
| `display.launch` | `{display, uri, action?="android.intent.action.VIEW", type?, package?, newTask?=false, user?=0}` | `{component, chooser, user?}` (or `browser.open`'s result plus `component`): an intent with `action`, `uri` as its data (and MIME `type`) started on the display, as a link or a calendar entry is opened (`content://com.android.calendar/events/<id>`, `geo:`, `market:`, `mailto:`). A `http` or `https` VIEW without another `package` opens the display's Chromium window like `browser.open`, always the main user's; anything else starts the activity Android resolves for `user`, limited to `package` if given: `not_found` when none of that user's apps handles it, `chooser:true` when Android shows its chooser on that display. Feature `launchUri`; `user` with `appUsers` ([Profiles](#profiles)) |
| `browser.open` | `{display?=0, url?="about:blank", newWindow?=false, session?}` | `{display, taskId, created, session?}`: the URL in that display's Chromium window, created if the display has none, or in a new one with `newWindow`. `created:false` with `newWindow` means that Chromium took no more windows and the newest one on the display got the URL; `too_many_windows` that the display has none either ([Browser per display](#browser-per-display)) |
| `browser.close` | `{display?=0}` | closes that display's Chromium window, or without one the newest there that [may be closed](#browser-per-display) |
| `browser.list` | | `{windows:[{display, taskId, routed}]}`: every Chromium window; `routed` for the one Popcan opened for its display |
| `browser.sessions.list` | | `[{name, bytes, sites:[host], pages:[{id, url, title, display?}]}]`: the browser's sessions, the shared one first with the name `""` ([Browser sessions](#browser-sessions)) |
| `browser.sessions.clear` | `{name, site?}` | `{cookies}`: signs a session out of a site and its subdomains, or of every site, and deletes what they stored; `site` is a host name, a port in it is ignored |
| `browser.sessions.remove` | `{names:[name]}` | `[name]`: closes their pages, deletes them and answers which are gone; never the shared one |
| `tasks.list` | `{display?}` | `{tasks:[{taskId, display, package?, component?, top?}]}`: running tasks and the display each is on |
| `display.screenshot` | `{id, format?="png"\|"jpeg", quality?=80, maxSide?}` | `{id, width, height, format, png\|jpeg}`: the screen of display 0 or the last frame of a Popcan display, base64 under the key named by `format`; `quality` (1 to 100) is JPEG's, `maxSide` (or `maxSize`, as in `ui.capture`; at most 4096) scales the longer side down. `unsupported` for Android's other displays. Feature `screenshots` for display 0 and the options |
| `camera.image` | `{camera?="both"\|"back"\|"front", data}` | `{width, height}`: a still picture (JPEG, PNG, WebP; base64, up to 16 MiB) the camera shows while no stream feeds it |
| `camera.clear` | `{camera?="both"}` | removes the still picture; without a stream the camera shows color bars |
| `camera.status` | | `{cameras:[{camera, open, width?, height?, fps?, source:"stream"\|"image"\|"none"}]}` |
| `microphone.status` | | `{available, streaming, recording, packages}` |
| `sensors.list` | | `{sensors:[{sensor, active, periodUs, values}]}` |
| `sensors.set` | `{sensor, values}` | the sensor's current reading |
| `location.set` | `{latitude, longitude, accuracy?=5, altitude?, speed?, bearing?, package?, user?=0, uid?}` | the location every provider reports, or a per-app/per-UID override |
| `location.clear` | `{package?, user?=0, uid?}` | clears a per-app override or removes all test providers |
| `device.state` | | `DeviceState` |
| `device.rotation` | `{rotation: 0\|1\|2\|3\|"auto"}` | quarter turns from portrait, locked; `auto` follows the accelerometer |
| `device.battery` | `{level?, plugged?="none"\|"ac"\|"usb"\|"wireless", charging?, powerSave?}` | |
| `device.batteryReset` | | the real battery state again, battery saver off |
| `device.locale` | `{locales}` | BCP 47 tags in order, comma-separated (`ru-RU,en-US`) |
| `device.time` | `{timezone?, hour24?}` | an IANA zone; automatic time zone goes off |
| `device.theme` | `{dark?, accent?="#RRGGBB"\|null, style?}` | |
| `device.network` | `{airplane?, wifi?}` | |
| `nfc.state` | | `{available, enabled, rf, polling, listening, remote, hce}`: see [NFC](#nfc) |
| `nfc.enable` | `{on}` | `{enabled}`: turns Android's NFC on or off |
| `nfc.tag` | `{type: 2\|4, chip?="ntag216"\|"ntag215"\|"ntag213", uid?, records?\|ndef?\|memory?, readOnly?=false}` | `{id}`: an NDEF tag held to the phone |
| `nfc.card` | `{uid?, atqa?, sak?="20", ats?\|historical?, timeoutMs?=5000}` | `{id}`: an ISO-DEP card whose APDUs the portal answers |
| `nfc.respond` | `{id, seq, data}` | answers `nfc.apdu` `seq` with a response APDU (base64, status word included) |
| `nfc.reader` | | `{id, listening}`: a reader held to the phone, for apps' host card emulation |
| `nfc.transceive` | `{id?, data, timeoutMs?=5000}` | `{seq, data}`: sends a command APDU to the phone and returns its response |
| `nfc.remove` | `{id?}` | takes the tag, card or reader away |
| `ui.tree` | `{display?, compact?=false, brief?=false}` | `{windows:[Window], truncated, moving?}`: every window of every display (or one) with its nodes |
| `ui.find` | `Selector & {limit?=20}` | `{matches:[Node], moving?}` |
| `ui.act` | `(Selector \| {ref} \| {nodeId}) & {action?="click", value?, progress?, start?, end?, granularity?, extendSelection?, customId?, timeoutMs?=5000}` | `{ref, nodeId?, via:"accessibility"\|"tap"}`; `nodeId`, the actions after `showOnScreen` and their parameters: feature `uiBridge` |
| `ui.wait` | `Selector & {gone?=false, timeoutMs?=5000}` | `{match?, moving?}` |
| `ui.scrollTo` | `Selector & {container?, maxScrolls?=20}` | `{match, scrolls, moving?}` |
| `ui.watch` | `{on?=true, display?}` | `{watching, displays?, leaseMs?}`: `ui.changed` events while on, for `leaseMs` (30 s) from the last call that turned it on, so a client that goes on listening calls it again every 10 s. Without `display` it watches every display (or stops); with it, it adds or removes that display (`displays` lists them), and removing one while every display is watched is `bad_params`. Global, not per connection. `display`: feature `uiWatchDisplays` |
| `ui.capture` | `(Selector \| {ref} \| {nodeId}) & {pad?=0, maxSize?, timeoutMs?=5000}` | `{ref, display, bounds, width, height, png}`: the screen cropped to the element (base64 PNG) |
| `ui.views` | | `{text}`: the focused activity's View hierarchy (`dumpsys activity top`) |
| `ui.subscribe` | `{display, on?=true, renew?=false, throttleMs?=200}` | `{displays, throttleMs?, leaseMs?, paused?}`: `ui.snapshot` of that display, then `ui.delta` and the other bridge events while on; `throttleMs` is kept between 100 and 300. Global, not per connection; subscribing again sends a fresh snapshot, `renew:true` only extends the lease. A subscription not renewed within `leaseMs` (30000) is dropped. Feature `uiBridge` ([UI bridge](#ui-bridge)) |
| `ui.global` | `{action, display?=0}` | `{via:"accessibility"\|"key"}`: `action` is `back`, `home`, `recents`, `notifications`, `quickSettings`, `powerDialog` or `lockScreen`. Feature `uiBridge` ([UI bridge](#ui-bridge)) |
| `a11y.state` | | `A11yState` ([Reading the screen](#reading-the-screen)) |
| `a11y.set` | `{mode?, excludePackages?}` | `A11yState`: omitted keys keep their value; kept across restarts. Feature `a11yMode` |
| `input.tap` | `{display?=0, x, y, ms?=50, wait?=true}` | |
| `input.swipe` | `{display?=0, x1, y1, x2, y2, ms?=300, wait?=true}` | |
| `input.touch` | `{display?=0, events:[{type:"down"\|"move"\|"up"\|"cancel", pointers:[{id, x, y}], pointer?, delayMs?}], wait?=true}` | any gesture, up to 10 pointers |
| `input.key` | `{display?=0, code, meta?=0, action?="press"\|"down"\|"up", wait?=true}` | a key event to the display's focused window |
| `net.state` | | `NetState` |
| `net.log` | | `{lines:[{time, message}]}`: what popcan-net said since it started, oldest first: the first 16 lines and the newest 48, each at most 1000 bytes, `time` in ms since the epoch; `helper_unavailable` while popcan-net is down. Feature `netLog` ([Network routes](#network-routes)) |
| `net.routes.set` | `{routes:[Route], mitm?:Mitm\|null}` | `NetState`: replaces every route; `mitm` absent keeps the listener, `null` removes it |
| `net.default.set` | `{route:"direct"\|id, mitm?=false}` | `NetState`: the choice of every app without its own |
| `net.apps.set` | `{apps:[{package?, uid?, route?:"direct"\|id\|null, mitm?:bool\|null}]}` | `NetState`: upserts per-app choices, of packages that aren't installed too (feature `pendingChoices`); `null` falls back to the default |
| `net.apps.clear` | | `NetState`: every app follows the default |
| `net.reset` | | `NetState`: no routes, no MITM, everything direct |
| `net.owner` | `{proto:"tcp"\|"udp", src, srcPort, dst, dstPort}` | `{uid, packages, sharedUserId?, route, mitm}`: the app owning that socket |
| `net.uids` | | `{uids:[{uid, packages, sharedUserId?}]}`: every app uid |
| `net.downloads.retry` | `{uids:[uid]}` | `{started}`: the `DownloadManager` downloads of these apps that wait for another try start now. Feature `downloadsRetry` ([Network routes](#network-routes)) |
| `packages.install` | `{upload \| uploads:[id], splits?="device"\|"all", replace?=true, grant?=true, downgrade?=false}` | `{id, queued}`: queues the install and returns; the outcome comes as `packages.installed` or `packages.failed` with this `id` (the first upload's) |
| `packages.info` | `{upload \| uploads:[id], splits?}` | `PackageInfo`: what `install` would do, without installing |
| `packages.list` | `{thirdParty?=true, allUsers?=false}` | `{packages:[{package, versionName?, versionCode, splits, installer?, system, enabled, firstInstall, lastUpdate, signers, signerLineage?, users?, disabledUsers?}]}`, sorted by package, disabled apps included: the main user's apps, or with `allUsers` those of every clone profile too, each with the `users` that have it and, with `appUsers`, the `disabledUsers` among them; `enabled` is the main user's |
| `packages.uninstall` | `{package, keepData?=false, user?=0}` | `{package, keptData, user?}` |
| `packages.uploads` | | `{uploads:[{id, name?, size, complete, busy, expiresAt?}]}` |
| `packages.discard` | `{upload}` | `{upload}`: deletes a finished upload now |
| `packages.dexopt` | | `{started:true, running, startedAt}`: starts Android's background compilation of apps and answers at once; while it runs a second call joins it ([App compilation](#app-compilation)) |
| `packages.dexopt.state` | | `DexoptState`: `{running, startedAt?, endedAt?, result?:"done"\|"cancelled"\|"failed"}` |
| `packages.dexopt.cancel` | | `DexoptState`: stops the compilation; `running:true` when it did not stop within 5 s |
| `services.state` | | `ServicesState` |
| `services.configure` | `{microg?:bool, store?:bool}` | `ServicesState`: turns microG and Popcan Store on or off; at least one of the two, an omitted one keeps its state |
| `store.auth.status` | | `StoreAuth` |
| `store.auth.select` | `{mode:"none"\|"anonymous"\|"microg"\|"manual", account?, signIn?=false, display?=0}` | `{status:StoreAuth, action?:"consent"\|"sign_in", display?}`: chooses how the store talks to Google Play; an `action` is on `display`, waiting for the owner |
| `store.search` | `{query, page?}` | `{apps:[StoreApp], next?}` |
| `store.details` | `{packages:[package]}` | `{apps:[StoreApp], missing:[package]}`, 1 to 50 packages |
| `store.reviews` | `{package, sort?="helpful"\|"newest", page?}` | `{package, reviews:[StoreReview], next?}`: up to 20 reviews from Play; feature `storePage` ([Looking up](#looking-up)) |
| `store.updates` | `{packages?:[package]}` | `{updates:[StoreUpdate], missing:[package], checked, truncated}`: installed apps that Play has a newer version of |
| `store.install` | `{id?, package, versionCode, users?:[user], expectedSigners?:[sha256], grant?=true}` | `{id, queued}`: queues an install or update; the outcome comes as `store.installed` or `store.failed` with this `id` |
| `store.cancel` | `{id}` | `{id}`: stops an install; `store.failed` with `cancelled` follows |
| `store.installs` | | `{installs:[StoreInstallState]}`: the running, the waiting and the last ended ones |
| `accounts.google.list` | | `{accounts:[{email}]}` |
| `accounts.google.add` | `{display}` | `{display, component}`: opens microG's sign-in screen on that display |
| `accounts.google.remove` | `{email}` | `{accounts:[{email}]}`: removes the account from the phone, returns what is left |
| `clipboard.get` | `{user?=0}` | `Clip` |
| `clipboard.set` | `{text, html?, label?="Popcan", sensitive?=false, user?=0}` | `Clip`: replaces the primary clip; `text` and `html` at most 131072 characters each |
| `clipboard.clear` | `{user?=0}` | `{empty:true}` |
| `net.isolation.state` | | `Isolation`; `helper_unavailable` while popcan-net is down |
| `net.isolation.set` | `{ports:[port], subnets?:[cidr]}` | `Isolation`: replaces the extra ports app uids may not reach on the device's own addresses (at most 64) and the extra subnets they may not reach at all (at most 32, none wider than /8 or /16 for IPv6, not loopback; omitted means none), kept across boots |
| `apps.launch` | `{package, display?=0, user?=0, activity?, newTask?=false, url?}` | `{component, package, display, user?}`: `display.launch` with the main screen as default |
| `apps.stop` | `{package, user?=0}` | `{package, user?}`: force-stops the app (all its processes, alarms and jobs, as `am force-stop`) |
| `apps.clearData` | `{package, user?=0}` | `{package, user?}`: deletes its data, as Settings' "Clear storage" (the app is stopped) |
| `apps.clearCache` | `{package, user?=0}` | `{package, user?}`: deletes its cache directories only |
| `apps.running` | `{package?, user?}` | `{processes:[{process, pid, uid, packages, importance, user?, frozen?}]}`: every running app process, sorted by pid; `frozen:true` (feature `appFrozen`) while Android's freezer holds it |
| `apps.freeze` | `{package, user?=0, frozen?=true}` | `{package, user?, frozen, pids}`: freezes or unfreezes an app's running processes (`appFreeze`) |
| `apps.close` | `{package, user?=0, watched?=[display]}` | `{package, user?, closed, tasks, running, kept?}`: removes the app's tasks and lets its process go, as a swipe in the recent apps; with `kept` no task was touched (`appClose`, [Closing an app](#closing-an-app)) |
| `profiles.list` | | `{profiles:[{user, type, name, running, storage}]}`: lists Android user 0 and clone profiles; `storage` says whether its shared storage is mounted (`profiles`) |
| `profiles.ensure` | `{user? \| name?, fresh?=false}` | `{user, type, name, running, storage, created}`: ensures a running clone profile and waits up to 10 s for its shared storage; with `storage:false` it runs without it (`profiles`) |
| `profiles.remove` | `{user}` | `{user, removed}`: deletes a clone profile (`profiles`); once Android has dropped the user, the phone's NFC forgets the cards of its apps |
| `profiles.stop` | `{user? \| idle?=false}` | `{user?, stopped, stoppedUsers}`: stops a clone profile or all idle clones; the answer does not wait for Android to end its apps, and `profiles.ensure` before that calls the stop off, so nothing of the profile restarts (`profiles`) |
| `profiles.policy` | `{maxClones?, idleTimeoutSec?}` | `{maxClones, idleTimeoutSec, activeClones, totalClones}`: configures clone limit (1..999, default 256 / `POPCAN_MAX_CLONES`) and idle background stop timeout in seconds (0 = off, default 300) (`profiles`) |
| `profiles.install` | `{package, user}` | `{package, user}`: links an already-installed package into a clone profile and answers once Android has told everybody of it, after 6 s at the latest: a notification the app posts before that is taken down (`profiles`) |
| `display.keyframe` | `{display?=0}` | `{display, streams}`: every [screen stream](#screen-streams) of that display sends a keyframe next |
| `display.streams` | | `{streams:[{display, width, height, bitRate, maxFps, frames, bytes, since}]}` |
| `files.list` | `{user?=0, path?="/", offset?=0, limit?=500}` | `{user?, path, entries:[{name, type, size, mtime}], total}`: see [Shared storage](#shared-storage) |
| `files.stat` | `{user?=0, path}` | `{path, type, size, mtime}` |
| `files.mkdir` | `{user?=0, path}` | `{user?, path, created}`: with parents; `created:false` if it was there |
| `files.move` | `{user?=0, from, to, overwrite?=false}` | `{user?, from, to}`: renames a file or directory, creating `to`'s parents |
| `files.delete` | `{user?=0, path, recursive?=false}` | `{user?, path, deleted}`: a file, an empty directory, or a tree with `recursive` |
| `files.recent` | `{after?=0, since?=0, limit?=100}` | `{files:[SavedFile], last, more?}`: files saved after the id `after` and since the time `since`, oldest first, at most 500 ([Saved files](#saved-files)) |
| `logs.read` | `{package?, uid?, pid?, since?, max?=500, level?="V", tag?\|tags?, buffers?}` | `{entries:[LogEntry], truncated}`: see [Logs](#logs) |
| `appdata.databases` | `{package, user?=0}` | `{package, user?, databases:[{path, size, mtime, wal}]}`: see [App data](#app-data) |
| `appdata.query` | `{package, user?=0, db, sql, readOnly?=true, maxRows?=500, maxBytes?=1048576, timeoutMs?=5000}` | `{columns, rows, truncated, immutable?}` |
| `appdata.list` | `{package, user?=0, part?="data", path?="/", offset?=0, limit?=500}` | `{package, user?, part, path, entries:[{name, type, size, mtime}], total}`: live access without stopping the app |
| `appdata.stat` | `{package, user?=0, part?="data", path}` | `{package, user?, part, path, type, size, mtime}` |
| `appdata.mkdir` | `{package, user?=0, part?="data", path}` | `{package, user?, part, path, created}` |
| `appdata.move` | `{package, user?=0, part?="data", from, to, overwrite?=false}` | `{package, user?, part, from, to}` |
| `appdata.delete` | `{package, user?=0, part?="data", path, recursive?=false}` | `{package, user?, part, path, deleted}` |
| `device.animations` | `{all?, window?, transition?, animator?}` | `{window, transition, animator}`: animation scales, 0 (off) to 10 |
| `device.sim` | `{reset?, absent?, country?, mcc?, mnc?, operator?, phoneNumber?}` | `{absent, country?, mcc?, mnc?, operator?, phoneNumber?, override}`: simulated SIM / carrier override; `reset` or `null`/`""` restores locale/timezone defaults |
| `device.gcm` | `{mode:"real"\|"synthetic"\|"off"}` | `{mode}`: push registration mode for `com.google.android.gms` (`real`, `synthetic` or `off`), the one microG gets while it is on (feature `services`: the choice is kept while microG is off); `DeviceState` carries `gcm` |
| `net.mitm.window` | `{packages?:[package], uids?:[uid], durationMs}` | `NetState`: opens (or with `durationMs:0` closes) a decryption window for those apps; see [Decryption windows](#decryption-windows) |
| `net.dns.set` | `{port:port\|null, all?=false}` | `NetState`: sends DNS to `127.0.0.1:<port>`: every direct app's DNS (its lookups through Android's resolver and its own DNS sockets) unless its choice has `dns:false`, and with `all` also the resolver lookups of root, the system and everyone else; `port:null` turns it off; see [DNS steering](#dns-steering) |
| `ca.list` | | `{certificates:[CaCert]}`: user 0's added CAs; see [Runtime CAs](#runtime-cas) |
| `ca.add` | `{pem}` | `CaCert`: adds one CA certificate to the user store, approved, without a reboot |
| `ca.remove` | `{sha256}` | `CaCert`: removes a CA `ca.add` (or a user) added |
| `apps.permissions` | `{package, user?=0}` | `AppPermissions`: the app's runtime permissions by group, as Settings shows them; see [App settings](#app-settings) |
| `apps.permissions.set` | `{package, group, level, user?=0}` | `AppPermissions` after the change; `level:"default"` drops the owner's choice ([Permission policy](#permission-policy)) |
| `apps.enabled.set` | `{package, enabled, user?=0}` | `{package, enabled, user?}`: disables the app for the user (Settings' "Disable", `pm disable-user`) or enables it again |
| `apps.sizes` | `{packages?:[package], user?=0}` | `{sizes:[{package, app, data, cache}], user?}`: bytes on internal storage, every installed package (at most 1000) when `packages` is omitted |
| `apps.access` | `{package, user?=0}` | `AppAccess`: battery use, background data, overlay, unknown sources, links, exact alarms, hibernation, full-screen intents, all files |
| `apps.access.set` | `{package, user?=0, battery?, backgroundData?, overlay?, installUnknown?, openLinks?, exactAlarm?, hibernation?, fullScreen?, allFiles?, links?}` | `AppAccess` after the change; absent fields stay as they are |
| `permissions.policy.get` | | `PermissionPolicy`: what the device grants apps by itself, with `lastPass` once a pass over every app finished ([Permission policy](#permission-policy)) |
| `permissions.policy.set` | `PermissionPolicy` | `PermissionPolicy` as stored; every app is reconciled with it in the background |
| `packages.export` | `{package, user?=0}` | `PackageExport`: what an [export](#export) of the installed app would send |
| `ime.suppress` | `{on}` | `{suppressed}`: keeps the keyboard hidden while typing through `ime.*` and `input.key` still works, kept across restarts |
| `device.storage` | | `{dataBytes, dataTotal, dataFree}`: the data partition, in bytes |

`ime.*` calls that act on text need a focused editor and the Popcan keyboard
as the current input method; otherwise they fail with `no_editor`. Without a
text field Android connects the keyboard to a stand-in that takes any text and
turns at most a single character into a key press. The owner's calls go to it as
before, an agent's `ime.commit`, `ime.compose`, `ime.finishCompose`,
`ime.delete`, `ime.select` and `ime.action` are `no_editor` then. An app that
reads keys itself (a terminal, a game, a page with input of its own) takes them
from `input.key`; `ime.key` without a `display` works there too. An app that gives the keyboard a
connection of its own counts as a text field, whatever it does with the text.

## Events

| Event | Data |
|---|---|
| `ime.start` | the focused editor: `package, fieldId, inputType, class, variation, flags, multiLine, password, imeOptions, actionId, action, noEnterAction, actionLabel?, hint?, label?, locales?, selectionStart, selectionEnd, restarting` |
| `ime.finish` | `{}`: the editor lost focus |
| `ime.shown`, `ime.hidden` | `{}`: the keyboard window was shown or hidden |
| `ime.selection` | `{start, end, composingStart, composingEnd}` |
| `biometric.prompt` | `{modality, kind:"authenticate"\|"detect", user, operationId?}`: an app asked for authentication; answer with `biometric.respond` |
| `biometric.cancel` | `{modality}`: the app or the framework cancelled it |
| `biometric.answered` | `{modality, result}` |
| `biometric.enrolled` | `{modality, user, id}` |
| `notification.posted` | `Notification`: new or updated (same `key`) |
| `notification.removed` | `{key, user?, reason}`: `reason` is `NotificationListenerService.REASON_*` (1 click, 2 cancel, 3 cancel all, 8 app cancel, 18 snoozed, …) |
| `notification.ready` | `{}`: the listener (re)connected; call `notifications.list` |
| `passkey.create` | `{requestId, rp, user, origin, package, clientDataHash, pubKeyCredParams, excludeCredentials, authenticatorSelection, attestation, androidUser?}` |
| `passkey.get` | `{requestId, credentialId, rpId, origin, package, clientDataHash, userVerification, androidUser?}` |
| `passkey.cancel` | `{requestId}`: nobody waits for the answer any more: the app is gone, took its request back or 120 s passed; a later `passkey.respond` is `nothing_pending` |
| `autofill.query` | `{requestId, package, signers, user?, webDomain?, fields:[{hint?, type?, value?}]}`: an app's fillable fields; answer with `autofill.respond` |
| `autofill.get` | `{requestId, entryId}`: the user picked an offered entry; answer with `autofill.respond` |
| `autofill.cancel` | `{requestId}`: the app gave up or 120 s passed |
| `autofill.save` | `{requestId, package, signers, user?, webDomain?}`: the person at the phone chose to keep a login they typed; fetch it with `autofill.take`, then answer with `autofill.respond` |
| `autofill.done` | `{requestId, entryId, filled, reason?}`: what became of the login an `autofill.respond` gave for an `autofill.get`; `reason` is `no_value`, `gone` or `failed` ([Autofill](#autofill)) |
| `compose.request` | `ComposeRequest`: an app asked to write an email, send an SMS or dial a number |
| `compose.cancel` | `{requestId}`: the app waiting for a result went away, or 5 minutes passed |
| `camera.opened` | `{camera, width, height, fps}`: an app started streaming from that camera; feed it now |
| `camera.closed` | `{camera}` |
| `microphone.started` | `{packages}`: something records (again with the new list when it changes) |
| `microphone.stopped` | `{}`: nothing records any more |
| `sensors.active` | `{sensor, active, periodUs}`: an app started or stopped listening, or changed its rate |
| `net.changed` | `NetState`: after any change, including package installs and `helper` or `available` changing by themselves, as when the kernel takes rules it refused a moment before |
| `net.uids` | `{added:[{uid, packages, sharedUserId?}], removed:[uid]}`: apps installed, replaced or removed |
| `net.helper` | `{connected}`: popcan-net (dis)connected |
| `nfc.state` | `{enabled, polling, listening}`: NFC turned on or off, or Android changed what it polls for and listens as |
| `nfc.activated` | `{id, kind:"tag"\|"card"\|"reader"}`: Android selected it |
| `nfc.deactivated` | `{id, kind, type, reason}`: Android let it go; it stays in the field and is selected again |
| `nfc.removed` | `{id, kind, reason:"portal"\|"replaced"\|"timeout"\|"hal"}` |
| `nfc.apdu` | `{id, seq, data}`: a command APDU for the card; answer with `nfc.respond` |
| `nfc.tag.written` | `{id, ndef, records}`: an app wrote the tag's NDEF message |
| `ui.changed` | `{display, windowId, package?, kind:"window"\|"content"}`: per display at most one per 300 ms, sent 300 ms after the first change it covers (a `window` change wins over `content` ones), while `ui.watch` covers that display |
| `ui.snapshot` | `{display, seq, windows:[Window], nodes:[Node], truncated, paused?}`: the whole display, flat, after `ui.subscribe`, after a pause and whenever a delta would be larger ([UI bridge](#ui-bridge)) |
| `ui.delta` | `{display, seq, windows?, added:[Node], removed:[nodeId], changed:[Node], truncated}`: what changed since the last `ui.snapshot` or `ui.delta` of that display, at most one per `throttleMs` |
| `ui.announce` | `{display, kind:"announcement"\|"liveRegion"\|"toast", politeness:"polite"\|"assertive", text, windowId?, nodeId?, package?}` |
| `ui.focus` | `{display, kind:"input"\|"accessibility", windowId, nodeId, node}`: input or accessibility focus moved to that node |
| `ui.scrolled` | `{display, windowId, nodeId, scrollX, scrollY, deltaX, deltaY, itemCount?, from?, to?}`: the last scroll of each node, sent just before the `ui.delta` that shows it |
| `ui.paneTitle` | `{display, windowId, nodeId?, change:"appeared"\|"disappeared"\|"title", title, package?}` |
| `a11y.changed` | `A11yState`: the mode, the lists, the bridge or the service changed |
| `files.saved` | `{files:[SavedFile], last, more?}`: files on the shared storage became whole ([Saved files](#saved-files)) |
| `browser.opened` | `{display, taskId, created, url, from?, session?}`: a link was routed to a display's Chromium window ([Browser per display](#browser-per-display)); `url` and `from` come from the app and are untrusted |
| `browser.closed` | `{display, taskId, reason:"closed"\|"gone"}`: a display's routed Chromium window went away, closed by `browser.close` or `display.remove` (`closed`) or by anything else (`gone`), such as Chromium restarting itself after `device.locale`; checked once a second |
| `apps.started` | `{package, user?, display}`: an app started by Popcan has run for a second ([Starts of apps](#starts-of-apps)) |
| `apps.ended` | `{package, user?, display, kind, error?, own?, status, afterMs, cleared}`: it ended at its start |
| `clipboard.changed` | `Clip`: the primary clip changed, from an app or from `clipboard.set` |
| `packages.progress` | `{id, stage:"inspecting"\|"writing"\|"committing"\|"obb", bytes?, total?}`: at most two a second while writing |
| `packages.installed` | `{id, package, format, versionCode, versionName?, splits, obb?, ms}` |
| `services.changed` | `ServicesState`, after `services.configure` changed it, also when the call failed halfway |
| `packages.failed` | `{id, package?, code, message, installed?}`: `installed` is true when only the OBB files failed |
| `store.progress` | `{id, package, stage, bytes?, total?}`: at most about two a second and one per new stage ([Popcan Store](#installing)) |
| `store.installed` | `{id, package, versionCode, versionName?, previous?, users, splits?, obb?, ms}` |
| `store.failed` | `{id, package, versionCode, code, message, installed?, users?}`: `installed` is true when Android has the app and only a later step failed |
| `contacts.changed`, `calendar.changed` | `{dirty}`: something on the device changed Popcan contacts or events; `pull` them |
| `device.ready` | `{}`: the device finished booting; calls held for it are answered now ([Readiness](#readiness)) |
| `permissions.reconciled` | `{package, user?, granted:[permission], special:[name], applied:[{group, level}], skipped:[{permission, reason}]}` (`applied` also lists access choices, `group` naming the access and `level` its value): the permission policy changed something for an app or failed to ([Permission policy](#permission-policy)) |
| `appdata.audit` | `{op:"databases"\|"query"\|"list"\|"stat"\|"mkdir"\|"move"\|"delete"\|"read"\|"write"\|"export"\|"import", package?, user?, part?, ok, code?, ms, db?, sql?, rows?, parts?, bytes?, entries?, path?, peerUid?}`: after every app data operation, successful or not |

Editor fields such as `hint` and `label` come from the app in focus and are
untrusted display text.

## Biometric flow

1. `biometric.enroll` once per modality (or the user enrols in Settings;
   the fake sensor finishes an enrolment at once).
2. An app calls `BiometricPrompt.authenticate`; the HAL reports it and the
   server sends `biometric.prompt`.
3. The portal shows its own prompt and sends `biometric.respond` with
   `match` or `no_match`. `match` authenticates with the first enrolled
   template; `no_match` is a rejected attempt, and the prompt stays open
   for another try as on a real phone.

Between the app and the HALs the socket is internal:
`@popcan.biometrics.fingerprint` and `@popcan.biometrics.face`, served by the
HALs, line-based (`auth <user> <operationId>`, `detect <user>`, `cancel`,
`ok match|nomatch`, `enrolled <user> <id>` towards the app; `match`,
`nomatch` from it), not part of this protocol.

## Contacts and calendar sync

The portal owns the data; the device keeps a copy that apps read and edit
through the normal providers. Everything lives under one local account,
`Popcan` of type `app.popcan.device`, created at boot. Its sync adapters do
nothing: the portal syncs over this socket, as the account's sync adapter
(`CALLER_IS_SYNCADAPTER`), so its writes never mark rows dirty.

- **Ids.** `id` is the portal's id (1 to 256 characters), stored as the
  row's `SOURCE_ID` / `_SYNC_ID`. `version` is an opaque portal string
  (an etag), stored and returned untouched. `localId` is the provider's row
  id. A contact or event an app created on the device has no `id` until the
  portal acks it with one.
- **Push** upserts by `id` and replaces the whole item: its phones, emails,
  reminders and so on. `deleted:true` removes it for good. The portal wins:
  a push clears the item's local changes.
- **Pull** returns what apps changed or deleted since the last ack: `Change`
  is `{localId, id?, version?, localVersion, deleted, contact|event, createdBy?, user?}`. Ack
  each change with the `localVersion` it came with, plus the `id` and
  `version` the portal gave it. A contact without `id` that an app with a
  [visibility rule](#contacts-visibility) created carries `createdBy`, the
  packages of that app (feature `contactsGuard`). An event inserted or edited
  through Android's calendar intent carries `createdBy` (the caller package)
  and `user` (the Android user id: `0` for primary, `10+` for a clone
  profile), automatically under a writable `Popcan` calendar (creating one
  with `id:"default"` when none has been pushed yet). An item changed again after the pull fails
  the ack (`stale`) and shows up in the next pull. Acking a deletion removes
  the row.
- At most 500 items per call; strings up to 16 KiB; lists up to 50 entries.

`Contact`:

```json
{"id":"c1","version":"e3","starred":false,
 "name":{"display":"Ada Lovelace","given":"Ada","family":"Lovelace","middle":"","prefix":"","suffix":""},
 "phones":[{"number":"+44 20 7946 0000","type":"mobile"}],
 "emails":[{"address":"ada@example.com","type":"work"}],
 "addresses":[{"formatted":"12 St James's Sq, London","type":"home"}],
 "organization":{"company":"Analytical Engines","title":"Programmer"},
 "note":"…","photo":"<base64 JPEG or PNG, at most 1 MiB>","groups":["Family"]}
```

Phone types: `home`, `mobile`, `work`, `fax_work`, `fax_home`, `pager`,
`other`, `callback`, `car`, `company_main`, `isdn`, `main`, `other_fax`,
`radio`, `telex`, `tty_tdd`, `work_mobile`, `work_pager`, `assistant`,
`mms`. Email: `home`, `work`, `other`, `mobile`. Address: `home`, `work`,
`other`. Any of them may be `custom` with a `label`.

`groups` (feature `contactsVisibility`) are the portal's labels, at most 50
of 1 to 256 characters. Each is a group of the `Popcan` account whose
`SOURCE_ID` and title are the label, created on first use, so apps and the
Contacts app see them as labels; a push replaces the contact's memberships,
and a pulled contact lists the Popcan groups it is in.

`Event` (times in milliseconds since the epoch, UTC):

```json
{"id":"e1","version":"7","calendar":"work","title":"Stand-up","description":"…","location":"Room 3",
 "start":1765263600000,"end":1765264500000,"allDay":false,"timezone":"Europe/Berlin",
 "rrule":"FREQ=WEEKLY;BYDAY=MO","duration":"PT15M","exdate":"20261215T090000Z",
 "free":false,"status":"confirmed","reminders":[10]}
```

`calendar` is a calendar's `id` from `calendar.pushCalendars`; push the
calendars first. A recurring event (`rrule`) has `duration` (RFC 5545)
instead of `end`. An all-day event starts and ends at UTC midnight.
`status` is `confirmed`, `tentative` or `cancelled`; `reminders` are minutes
before the start. Pulled events also carry `localCalendarId`.

## Calendars of all accounts

Feature `calendarAccounts`. The methods above see only the calendars of the
`Popcan` account. These two read every calendar of the primary user, whichever
app or account it belongs to, and write nothing.

- `calendar.accounts` lists at most 200 calendars by `localId`; `truncated`
  says that there are more. `name`, `account`, `accountType` and `timezone`
  are cut at 256 characters. `visible` is what the owner chose in a calendar
  app; hidden calendars are listed too. `synced` is false for a calendar whose
  account keeps its events off the phone, so what `calendar.events` answers
  for it is not all there is.
- `calendar.events` answers the events of the calendar with the `localId`
  `calendar`, by their own `localId`, starting behind `after`. `limit` is at
  most 500, and a page ends earlier once it holds 512 Ki characters. While
  `more` is true, ask again with the last `localId` as `after`. An unknown
  calendar is `not_found`.
- `event` is an `Event` without `calendar` and `reminders`. It has `rdate`
  when it also takes place at other dates than its rule says (RFC 5545, as
  Android stores it). `title` and `location` are cut at 1000 characters and
  `description` at 4000. An occurrence that was moved or cancelled is an event
  of its own (`cancelled` when it does not take place), and the series still
  names its old time. With the feature `calendarOccurrences` such an event has
  `originalId`, the `localId` of the series, and `originalStart`, the start of
  the occurrence it replaces in milliseconds. `free` marks an event that does
  not take its time, and `exdate` holds starts that a series leaves out.
- Storage that does not answer is `internal`, never an empty list.
- `localId` can be used again by Android after a calendar was deleted, so a
  client that remembers a calendar compares its account and name too.
- Calendars that an app of a clone profile keeps in that profile are not
  listed. `calendar.changed` still speaks only of the `Popcan` account.

What these methods return was written by any app that may write calendars and
is untrusted.

## Contacts visibility

Feature `contactsVisibility`. The portal decides per app which contacts it
can read through the contacts provider; `READ_CONTACTS` still decides
whether it can read any. The APK is untouched: the image's
ContactsProvider filters every row it reads for an app by the caller's uid
(DECISIONS 59).

`contacts.visibility.set` stores a rule by package, so it holds for a
package installed later and survives a reinstall and a reboot:

- `all` (the default for every app): no filter; setting it removes the rule.
- `none`: the app sees no contact.
- `some`: the app sees the Popcan contacts whose portal `id` is in
  `contacts` and those in a group whose label is in `groups` (at most 10000
  ids and 500 labels, each 1 to 256 characters). A contact the device
  created that the portal hasn't acked has no `id` yet and is hidden,
  except from the app that created it.

With `none` and `some` an app still sees the raw contacts of accounts its
own authenticator owns (a messaging app's synced contacts), so its sync
adapter keeps working, and the contacts it created itself (below).
`Visibility` is `{package, mode, contacts?, groups?, installed, visible?,
created?}`: `contacts` and `groups` come with `some`; `visible` is how many
raw contacts the app can see and `created` how many of them it created,
once the device has computed them for an installed app. `ready` in the list is false until the
first computation after boot; until then apps with a rule see nothing.

What the filter covers: every read of contacts, raw contacts, data
(phones, emails, every MIME type), entities, lookups by phone number, email
or name, the filter and strequent lists, search suggestions, lookup keys,
contact photos, vCard export and the legacy `content://contacts` API. A
data row is shown when its raw contact is allowed; an aggregate contact is
shown when one of its raw contacts is, and its display name and photo then
come from whichever raw contact Android picked, which may be a hidden one
merged into it. A rule holds for every read after `contacts.visibility.set`
answers. A change to the contacts themselves (a push, a label added or
removed, an app's edit) reaches the apps' sets within about a second; a new
contact is hidden from apps with a rule until then.

Writes (feature `contactsGuard`): an app with a rule and `WRITE_CONTACTS`
changes and deletes only raw contacts it can see, and adds data only to
them; everything else is a silent no-op that answers 0 rows, `null` or, for
a photo, `FileNotFoundException` (`bulkInsert` still answers the number of
values it was given). That holds for updates and deletes by id,
by selection and by lookup key, `applyBatch` (its assertions see only
visible rows too) and `bulkInsert`, starring, ringtones, voicemail and
pinning, `undemote`, photos, aggregation exceptions (joining or splitting)
and group memberships. An update or delete of an aggregate contact that
also holds hidden raw contacts touches only the visible ones: their
options (`starred`, `pinned`, `custom_ringtone`, `send_to_voicemail`) are
set, and a delete removes only them. `contacts/delete_usage` is refused.

An app with a rule may insert raw contacts and groups. The provider records
the creating app (by app id, in its own table), and from then on that app
sees and edits them whatever its rule says, until it is uninstalled or the
portal sends `contacts.visibility.set` with `forgetCreated:true`, after which
only the rule decides. Its new raw contacts start with automatic
aggregation suspended (`AGGREGATION_MODE_SUSPENDED`; `DISABLED` stays), so
Android doesn't merge them into a hidden contact. Other apps and the
portal see them as usual: one in the `Popcan` account comes back in
`contacts.pull` with `createdBy`, and once the portal acks it with an `id`
it is a portal contact like any other; one with no account or in another
account stays on the device, as before, and only counts in `created` (add the `id` to a `some` rule to
keep it visible after `forgetCreated`). There is no approval step:
`READ_CONTACTS` and `WRITE_CONTACTS` already decide whether an app may add
contacts at all.

Hidden too, for apps with a rule: groups (labels) other than those of
accounts the app's authenticator owns and those it created, so their
titles, `groups_summary` and its counts; group membership rows of hidden
groups; `contacts/group/<title>` (always empty); aggregation exceptions that involve a
raw contact it can't see; the ungrouped counts of `settings` (`summ_count`, `summ_phones`)
(always 0); and the cached contact columns of the call log (`name`,
`numbertype`, `numberlabel`, `lookup_uri`, `matched_number`,
`normalized_number`, `formatted_number`, `photo_id`, `photo_uri`; always
`null`, the number and the call stay).

Root, system, shell, the system app and packages that share the contacts
provider's uid always see and write every contact; a rule for one of
those is refused. The stock Contacts app is an ordinary app: it sees
everything until the portal gives it a rule. Android's AppSearch contacts
indexer, which would hand every contact to any `READ_CONTACTS` holder
through global search, is turned off (`appsearch/contacts_indexer_enabled=false`)
from the first boot. A shared uid gets the strictest rule of its packages. Rules
apply to user 0; other users and work profiles are not filtered.

## Passkeys

The portal is the authenticator: it keeps the private keys and signs; the
device never sees a key. The system app is Android's credential provider
(a system `CredentialProviderService`, always enabled), so an app that asks
Credential Manager for a passkey, directly or through androidx.credentials,
gets Popcan's entries in the system sheet.

1. The portal sends `passkeys.sync` with the metadata of its passkeys
   (`id` and `userHandle` base64url, as in WebAuthn). The device offers
   them for their `rpId` and the request's `allowCredentials`. Without a
   connected client it offers nothing.
2. **Sign-in.** The user picks a Popcan passkey; the server sends
   `passkey.get`. The portal asks its user, then answers with
   `passkey.respond {requestId, authenticatorData, signature, userHandle?}`:
   `authenticatorData` is `SHA-256(rpId) ‖ flags ‖ signCount`, and
   `signature` is the credential key's signature over
   `authenticatorData ‖ clientDataHash`.
3. **Registration.** The user picks Popcan in the create sheet; the server
   sends `passkey.create`. The portal answers with
   `{requestId, credentialId, attestationObject, authenticatorData,
   publicKey, publicKeyAlgorithm}` (`publicKey` is the SPKI DER), and the
   device adds the passkey to the ones it offers.
4. Either may be refused with `{requestId, error}`: `cancelled`,
   `not_allowed`, `excluded` (a credential in `excludeCredentials` is the
   portal's) or `not_supported` (no algorithm in `pubKeyCredParams`). The
   app gets the matching WebAuthn error. No answer in 120 s cancels it.
5. The device sends `passkey.cancel` within about a second of the asking
   app's end or of the app taking its request back, and refuses an answer
   after that with `nothing_pending`: the app never got it, so a passkey
   made for it must not be kept.

**Clone profiles** (feature `profileLogins`). An app in a clone profile gets
the same sheet. `androidUser` in both events is the profile it runs in,
absent for the main user (`user` is WebAuthn's). A passkey with `users` in
`passkeys.sync` is offered only in those Android users, one without it in
all of them; the portal sets it for a login that belongs to one profile and
checks `androidUser` before it signs. A passkey made in a profile is offered
in that profile alone until the next `passkeys.sync`.

The device builds `clientDataJSON` (`type`, `challenge`, `origin`, and
`androidPackageName` for apps) and the WebAuthn JSON the app receives;
`clientDataHash` is its SHA-256, or the hash a privileged browser passed
in. `origin` is the browser's origin, or for an app
`android:apk-key-hash:<base64url SHA-256 of its signing certificate>`,
which is what the relying party checks against its `assetlinks.json`.

`devicectl authenticator keys.json` is a reference portal side: ES256 keys
in a file, flags UP, UV, BE and BS, `none` attestation, a sign counter per
key; it approves every request (`-deny` refuses them).

## Autofill

The portal keeps the credentials; the device is Android's autofill provider
(a system `AutofillService`), so an app or a web page with a fillable field
gets Popcan's entries in the autofill sheet. The `autofill` feature appears
in `hello` only when Popcan is the main user's selected autofill service.
With the feature `profileLogins` it is also the service of every clone
profile that has no other, and `user` in `autofill.query` is the profile of
the asking app, absent for the main user: a login bound to one profile must
not be offered in another.

1. A field focuses. The device sends `autofill.query` with the app's
   `package` and `signers` (the SHA-256 of its signing certificates,
   base64url) or, for a page in the pinned Chromium, its `webDomain`, and the
   `fields` it found (`hint` is what the device will put there, `username`,
   `password` or `one-time-code`, and absent for a field it leaves alone, such
   as one that isn't shown; `type` the field's input type, `value` any text already there). `package`, `webDomain` and
   the field text are untrusted display text; `webDomain` is kept only for
   the trusted Chromium and dropped for every other caller. When
   the screen names more than one site it is the touched field's, and the
   fields under another name are left out. A form in which
   the device finds nothing to fill sends no query.
2. The portal calls `autofill.offer {requestId, entries}` with the entries to
   show (an `id`, a `label` and an optional `username`); that resolves the
   query and the sheet appears, with the user name beside the label. An `autofill.respond {requestId, error}`
   instead refuses the query. Without a connected client, or if nothing
   arrives within the sheet deadline, the device offers nothing.
3. The user picks an entry; the device sends `autofill.get {requestId,
   entryId}`. The portal answers with `autofill.respond {requestId,
   username?, password?, otp?}` and the device fills the fields. The secret
   travels only in this exchange, at pick time. What a field is
   for is read from its autofill hint first, then its type (of the HTML element
   or the app), its name, id, label and placeholder, and last its place in the
   form. `username` goes into one field: the one that says user name or mail
   address, or the plain one right before the password, or in a form without a
   password the focused one. `password` goes into the current password only. A
   form that makes an account or sets a new password gets neither, and a field
   for something else (a postal code, a name, a search, a card) or one that
   isn't shown gets nothing. `otp` goes into the fields that say so; without
   one, into the focused number field of a form without a password.
   With as many such fields as the code has characters, each gets one.
   Then the device sends `autofill.done {requestId, entryId, filled,
   reason?}` with the `requestId` of the query and the get. `filled` says that
   Android got a value for at least one field; the device can't see what the app
   does with it. Otherwise `reason` is `no_value` (the login has nothing for
   these fields), `gone` (the app or the pick was closed before) or `failed`.
   None comes for a request that was refused or not answered. A person at the
   phone sees a short message when nothing was filled.
4. The portal may also fill on its own with `autofill.fill {display,
   entryId, user?}`, which sends its own `autofill.get`, awaits the matching
   `autofill.respond`, and sets the secret on the focused field of the
   display's top app. It returns `{filled}`.
5. `autofill.cancel {requestId}` ends a request the app gave up, that the
   framework cancelled, or that went unanswered.

**Saving** (feature `autofillSave`). A portal that keeps logins from the phone
sets `save` in its `autofill.offer`, also in one without entries. Without it
the phone never asks, so a portal that does not know the feature sees no
difference. A form that makes an account sends `autofill.query` too, with
fields that have no `hint`.

1. The person types a login and sends the form or leaves the app. Android asks
   whether to save the password. A name asked for on an earlier screen of the
   same app and site belongs to it. Of a form that changes a password the new
   one counts.
2. After a yes the device sends `autofill.save` with who the app is, exactly as
   in `autofill.query`. It holds neither the name nor the password.
3. The portal calls `autofill.take {requestId}`, which gives the login once,
   and ends the request within 120 s with `autofill.respond {requestId}` when
   it kept it, or with `error`: `declined` when the owner said no, anything else
   shows a short message on the phone. `autofill.cancel` ends one that went
   unanswered.

The phone does not ask for a one-time code, a card number, a PIN without a user
name, an app of Android itself, a page of the pinned Chromium that is not
`https`, or any other browser: a login bound to that browser would be offered
on every site. When only the typed text shows that it is one of these, Android
has asked already; after a yes nothing is sent and the phone shows the message.

**Credential Manager** (feature `autofillSave`). An app that asks Android's
Credential Manager for a password gets the same logins: the device sends
`autofill.query` with the fields `username` and `password`, shows the entries
that come within 2 s in Android's sheet and goes on with `autofill.get` and
`autofill.done`. An app that hands over a password to keep leads to
`autofill.query` without fields and, when the offer has `save` and the person
chose Popcan, to `autofill.save`. A caller that names an origin is served only
when it is the pinned Chromium, as for passkeys.

## Notifications

The system app is a notification listener (granted to itself at boot), so
the portal sees every notification and acts on it the way the shade would.
With `hideOnDevice` (the default) SystemUI shows no notification icons, no
heads-up and no shade, so the portal is the only place they appear. The
image has no status bar in either case (its height is 0): with
`hideOnDevice:false` heads-ups show over the app and the shade opens with a
swipe from the top edge, but no icons sit at the top.

`Notification`:

```json
{"key":"0|app.example|7|null|10071","package":"app.example","appLabel":"Example","id":7,"postTime":1765263600000,
 "channel":{"id":"chat","name":"Chat","importance":4},"importance":4,"category":"msg","group":"g1","groupSummary":false,
 "ongoing":false,"clearable":true,"foregroundService":false,"fullScreen":false,"visibility":0,"color":"#3F7DE8",
 "style":"android.app.Notification$MessagingStyle","title":"Ada","text":"Lunch at noon?","bigText":"…","subText":"…",
 "lines":["…"],"messages":[{"time":1765263600000,"sender":"Ada","text":"Lunch at noon?"}],"conversationTitle":"…",
 "progress":{"max":100,"current":40,"indeterminate":false},
 "hasContentIntent":true,"hasLargeIcon":false,"hasPicture":false,"customView":false,
 "actions":[{"index":0,"title":"Like","semantic":0,"contextual":false},
            {"index":1,"title":"Reply","semantic":1,"contextual":false,"inputs":[{"key":"text","label":"Reply","freeForm":true}]}]}
```

Fields an app did not set are absent. Titles, texts and labels are the
app's untrusted display text.

**Clone profiles** (feature `notificationUsers`). `user` is the Android user
whose copy of the app posted the notification, absent for the main user, in
the event, the list and `notification.removed`. A call that names a
notification takes its `user` beside the `key`; without it the call means the
main user, and one that belongs to another user is `not_found`. So a client
that shows a notification without its `user` can't act on a copy by mistake.
What an action, a reply or the content intent starts runs in the copy.

For alerts (a visual flash for a call or an alarm): `importance` is the
notification's effective importance as Android ranked it when it was posted
(the channel's, or what the owner or system changed it to; 4 high and
heads-up, 5 urgent), `channel.importance` the channel's own, both absent
when Android gave no ranking. `category` is the app's
`Notification.category` (`call`, `alarm`, `msg`, `reminder`, `event`, …).
`fullScreen` is true when the notification carries a full-screen intent,
also when Android stopped it from opening because the app may not
(`fullScreen` in `AppAccess`): the app asked for the screen as calls and
alarms do. `customView` marks notifications drawn with
the app's own layout: the portal gets their text and actions only. The
small icon is a mask to tint with `color`.

What stays on the device: full-screen intents (incoming calls, alarms)
still open their activity, and sounds and vibration still play (the sound
reaches the portal with the device's audio). Toasts are not notifications.

## Virtual displays and input

A Popcan display is a separate screen with its own focus: an app launched
on it runs, takes touches and keys, and stays resumed next to the apps on
other displays, so several apps can be driven at once. `Display`:

```json
{"id":2,"name":"popcan-1","width":1080,"height":2400,"dpi":420,"state":2,"popcan":true}
```

Displays are trusted and own their content: nothing mirrors onto them and
the main screen's apps stay where they are. `decorations` adds the system
bars and lets the home app show on the display. Displays live as long as
the system app; after a restart of it (or of the device) they are gone and
`display.list` shows only Android's. Each display created gets a new name
(`popcan-<n>`, counting from 1 since the system app started), so a name is
never reused for another display while the system app runs.
`display.screenshot` has the window manager capture the display when asked,
at its full size, windows with `FLAG_SECURE` included (feature
`protectedWindows`). Prefer JPEG with `maxSide` for
frequent screenshots (while nothing streams, Chromium and WebViews stop
drawing, so a screenshot then wakes them first and takes up to 0.9 s while
a web page is open): a 1080×2400 PNG is several MB of base64 on a JSON
connection whose replies come in order.

Coordinates are pixels of the display. Each display has its own input
queue: gestures on one display run in order, gestures on different displays
run at the same time. Replies on one connection come in request order, so a
client that drives several displays in parallel sends `wait:false` or uses
one connection per display. A gesture longer than 60 s is cut there.

With `wait:false` the reply to `input.tap`, `input.swipe` and to an
`input.touch` that opens with a `down` comes as soon as the first touch
reached a window, normally within milliseconds and before the gesture is
done: `{queued:true}`, or `rejected` when nothing took it. When that is not
known in time the reply is `{queued:true, pending:true}`: the touch may
still be refused, and that refusal is not reported. The reply waits 1 s at
most, 100 ms while an earlier gesture of the display still runs, and not at
all when the first touch's own `delayMs` is longer than that. A caller that
has to know sends `wait:true`. `display.remove` answers the gestures that
still wait for their turn with `not_found`. What happens to a gesture after its first touch is not reported, and
`input.key` and a touch that goes on from an earlier call answer at once.
An image from before DECISIONS 119 answered every `wait:false` call at once
and reported nothing, one from before DECISIONS 121 never says `pending`.

A gesture briefly speeds the compositor up (20 frames a second for 0.4 s)
so that its result is drawn and a screenshot taken next shows it.

With `wait:true` the reply comes once the gesture is done: its down and up
events each reached a window (the motion in between is not waited for),
or `rejected` when nothing on the display took one, such as a tap on an
empty display or where no window is, or a key on a display without a
focused window, or when Android couldn't dispatch it in time. A rejected or broken-off gesture is cancelled for whatever
window got its first events, so the display's next gesture starts clean;
the same happens with `wait:false`. A tap
sent right after `display.launch` may come before the app's window is
there and be `rejected`; wait for the app (`ui.wait`, or a screenshot) or
retry.

Stock Android drops a touch as untrusted while a window of another uid
that is not a trusted overlay covers the point (`InputDispatcher`'s touch
occlusion), the window manager's dim behind a dialog or bottom sheet
included. Popcan turns that protection off at every boot ([Touch
occlusion off](#touch-occlusion-off)): every window the window manager
makes allows touches through, and its dim layers are trusted overlays, so
a tap under a fading dim, a dimmed sheet or another app's untouchable
overlay reaches the window under it, from an agent, the live screen
(`wait:false`) and a finger alike. If Android still drops a touch as
untrusted (a layer outside the window manager), the call is `rejected` at
once and the error names what covered the point. An image from before
DECISIONS 81 answered a tap under a dialog's dim like this:

```json
{"id":9,"ok":false,"error":{"code":"rejected","message":"…","obscured":{"uid":1000,"package":"","window":"Dim Layer for - Task=42#153"}}}
```

`obscured.window` is the window's name in the input dispatcher (empty when
it isn't known) and `package` its owner's package (empty for windows of the
system); both are untrusted display text, at most 128 characters (UTF-16
units, the Go client cuts them again to 128 bytes). The device reads them
from the dispatcher's log through `popcan-data`, matching the stack of
covering windows to the touch's point, so they are left out when the
helper is not running or when drops at other points disagree. A touch that
reached a window late (an answer slower than 500 ms) is plain `rejected`.

A sheet that closes also takes its window away under a gesture. Its app
animates the sheet out inside its own window, which still takes touches,
and removes the window when the animation ends; the window then stays in
the dispatcher's list for a frame without its input channel. A `down`
sent meanwhile lands on the closing sheet and the rest of the gesture
reaches nothing, or the `down` itself is refused with no cover in the log.
With `inputSettle` a waited gesture is injected into the display's top
app (its top task's package, Android's targeted injection, which refuses
an event for a window of another uid without delivering it); when the
first touch lands on another uid's window, such as the keyboard or a
system dialog, it is sent there untargeted as before. A targeted first
touch refused because the window at the point lost its input channel (the
dispatcher's log says so and shows no untrusted drop) is sent again every
50 ms for up to 1 s; refused for a reason the log doesn't show, it is
`rejected` at once. A targeted
gesture whose later event is refused at once (its window went away) is
sent again from its first touch when that window was already closing: the
device sent Back or Escape (`input.key` code 4 or 111) to the display
less than 1 s before the gesture began, or the first touch was refused
before it landed. It is sent again while less than 1 s has passed since
the gesture began, at most five times; the restarted first touch waits
for a removed window like the first one did, and the restarted gesture can only
land on a window of the same app. A window that closes in answer to the
`down` itself, such as a menu or popup dismissed by a touch outside it,
gets no second tap: the call is `rejected`, as a finger's tap would only
have closed the menu. A window of another app is never waited for and its
gestures are never sent again, so no app can choose when a touch reaches
what is under its window.

`input.touch` events are sent in order, each after its `delayMs`. `pointers`
lists every finger that is down after the event (for `up`, before it);
`pointer` names the finger that goes down or up, the last one by default:

```json
{"id":1,"method":"input.touch","params":{"display":2,"events":[
  {"type":"down","pointers":[{"id":0,"x":300,"y":1200}]},
  {"type":"down","pointer":1,"pointers":[{"id":0,"x":300,"y":1200},{"id":1,"x":700,"y":1200}],"delayMs":20},
  {"type":"move","pointers":[{"id":0,"x":200,"y":1200},{"id":1,"x":800,"y":1200}],"delayMs":16},
  {"type":"up","pointer":1,"pointers":[{"id":0,"x":200,"y":1200},{"id":1,"x":800,"y":1200}],"delayMs":16},
  {"type":"up","pointers":[{"id":0,"x":200,"y":1200}]}]}}
```

### Touch occlusion off

The image's `services.jar` makes `WindowState.getTouchOcclusionMode`
return `ALLOW` and marks each dim layer a trusted overlay when the window
manager creates it (DECISIONS 81). The owner chose this: agents and the
portal are the only input, and a tap that the screen shows landing must
land. The trade-off is Android's tapjacking protection: an app with
overlay access can draw an untouchable window over another app and the
touches still reach that app, as on Android before 12. The
`block_untrusted_touches` global setting does nothing on Android 16.

## Email, SMS and dial requests

The system app is the device's only email, messaging and phone app: it
handles `mailto:` (`SENDTO`, `VIEW`, and `SEND` / `SEND_MULTIPLE` of
`message/rfc822`), `sms:`, `smsto:`, `mms:`, `mmsto:` (`SENDTO`, `VIEW`) and
`tel:` (`DIAL`, `VIEW`, and `DIAL` without a number), shows nothing and
raises `compose.request`. Links in Chromium reach it the same way.

`ComposeRequest`:

```json
{"requestId":"3f0c…","kind":"email","action":"android.intent.action.SENDTO","uri":"mailto:ada@example.com?subject=Hello",
 "caller":"app.example","forResult":false,"to":["ada@example.com"],"cc":["bob@example.com"],"subject":"Hello","body":"Hi there",
 "attachments":[{"index":0,"type":"text/plain","name":"note.txt","size":13}]}
```

`kind` is `email`, `sms` or `dial`. A dial request carries `number` instead
of recipients, subject, body and attachments; an SMS request has `to` and
`body`. `bcc` and `html` appear when the app set them. Recipients come from
the URI and the standard extras (`EXTRA_EMAIL`, `EXTRA_CC`, `EXTRA_BCC`,
`address`), the body from the URI's `body`, `EXTRA_TEXT` and `sms_body`.
Attachments (`EXTRA_STREAM`, clip data) are copied when the request arrives,
at most 10, 16 MiB each and 32 MiB in all; one that is not copied has
`skipped`: `too_many`, `too_large` or `unreadable`, and no `size`. Every
field is the calling app's untrusted text, `caller` included unless the app
asked for a result (then Android names it).

When the app only started the activity (`forResult: false`) it is back on
screen at once; the request stays for `compose.attachment` until
`compose.respond` or 10 minutes. When it waits for a result
(`startActivityForResult`), the app stays paused behind an invisible
activity until `compose.respond`: `sent` returns `RESULT_OK`, `cancelled`
`RESULT_CANCELED`. The back key, or 5 minutes without an answer, returns
`RESULT_CANCELED` and raises `compose.cancel`.

`ACTION_CALL` (calling without the dialer, which needs `CALL_PHONE`) stays
with Telecom and fails without a SIM; it does not reach the portal.

## Camera and microphone

The device has a back and a front camera and a microphone whose picture and
sound come from the portal. Media go over two more abstract sockets, with
the same peer rule as `@popcan.device` (root, shell, system); the JSON
protocol only reports and sets still pictures.

### Camera feed: `@popcan.camera.feed`

The client sends one JSON line, the server answers `{"ok":true}` or `{"ok":false,"error":…}`
and closes, then the client sends frames, each a big-endian uint32 length
and that many bytes, up to 16 MiB:

```json
{"camera":"both","format":"jpeg"}
```

| `format` | A frame | |
|---|---|---|
| `jpeg` | one image (JPEG, PNG or WebP) | decoded with `BitmapFactory`; larger than 1920 px on a side is scaled down |
| `i420` | `width × height × 3/2` bytes of planar YUV 4:2:0 | needs even `width` and `height` in the header, up to 4096 |
| `h264` | one Annex B access unit; the first carries SPS and PPS | decoded with MediaCodec; `width` and `height` in the header are a hint |

`camera` is `back`, `front` or `both`. A newer feed for a camera replaces the
older one. The camera shows the newest frame for two seconds; after that,
or when the feed closes, it falls back to the still picture from
`camera.image`, and without one to color bars. Frames of any size are
center-cropped to what the app asked for, so a landscape feed fills a
portrait preview by cutting its sides. The cameras report a sensor
orientation of 90° (back) and 270° (front), so apps rotate the picture the
way they would on a phone.

Feeding costs nothing while no app has a camera open: `camera.opened` says
when one does and with what size, `camera.closed` when it stops, and
`camera.status` tells a client that connects later.

### Microphone: `@popcan.microphone`

The client sends

```json
{"format":"s16le","rate":48000,"channels":1}
```

gets `{"ok":true}`, then streams raw PCM at real-time pace: signed 16-bit
little-endian, 48 kHz, 1 or 2 channels (mono is played on both). One
stream at a time; a new connection replaces the old one. Without a stream
apps record silence.

Every recording is captured, whatever its source (`MIC`, `CAMCORDER`,
`VOICE_RECOGNITION`, `VOICE_COMMUNICATION`, `UNPROCESSED`, …), from Java,
native code and WebView alike. `microphone.started` carries the packages
that record, so the portal can start sending only then.

## Sound output

The system app streams what the device plays (feature `audioOut`): media, games, calls, alarms, notifications and ringtones of every app, Chromium and WebView included. It registers an `AudioPolicy` with a loop-back mix on every playback usage (`MODIFY_AUDIO_ROUTING`) while at least one client listens, and drops it when the last one leaves, so nothing is captured and nothing is rerouted while nobody listens.

- Apps that opt out of capture (`allowAudioPlaybackCapture="false"`, `ALLOW_CAPTURE_BY_NONE` or `ALLOW_CAPTURE_BY_SYSTEM`) are captured too: the opt-out restricts screen recorders that use `MediaProjection`, and this is a remote control of the whole device, whose only listener is its owner. Protected content works the same way as on the screen: there is none on this image (no DRM HAL).
- While someone listens, playback goes to the stream instead of the device's own output, which on this image is a silent stub. Apps play at the volume the device keeps at its maximum ([DECISIONS 23](DECISIONS.md)), so the client sets its own.
- The stream is continuous and paced in real time: silence when nothing plays, never a pause, so a client can keep its playback clock from the byte count or the `pts`.
- Sound reaches the stream at 48 kHz stereo; lower rates and mono are mixed down on the device.

### Socket: `@popcan.audio`

Same peer rule as `@popcan.device` (root, shell, system), at most 4 clients at once, each with its own format; a fifth gets `busy`. The client sends one JSON line:

```json
{"format":"opus","sampleRate":48000,"channels":2,"bitrate":128000}
```

| Field | Default | |
|---|---|---|
| `format` | required | `opus` or `pcm` |
| `sampleRate` | 48000 | 8000, 12000, 16000, 24000 or 48000 |
| `channels` | 2 | 1 or 2 |
| `bitrate` | 64000 per channel | Opus only, 6000 to 510000 bits per second |

The device answers one JSON line, `{"ok":false,"error":{code,message}}` and closes (`bad_params`, `busy`, `unsupported` when there is no Opus encoder, `internal` when playback can't be captured), or a header followed by the stream.

`pcm`: raw signed 16-bit little-endian samples, channels interleaved, no framing, from the byte after the header line:

```json
{"ok":true,"format":"pcm","encoding":"s16le","sampleRate":48000,"channels":2}
```

`opus`: Opus packets from Android's encoder (`c2.android.opus.encoder`, MediaCodec), usually 20 ms each. The header carries the Opus identification header, base64, for decoders that want one (WebCodecs' `description`, an Ogg muxer), and its pre-skip:

```json
{"ok":true,"format":"opus","sampleRate":48000,"channels":2,"bitrate":128000,"framing":"length-pts","preSkip":312,"opusHead":"T3B1c0hlYWQBAjgBgLsAAAAAAA=="}
```

Each packet is a frame: a big-endian uint32 length (1 to 65536), a big-endian int64 `pts` in microseconds since the stream started (the first is 0), then that many bytes of one Opus packet. `pts` grows by each packet's duration; it doesn't count the pre-skip, which a decoder drops from the start of its output.

Closing the connection stops the stream. A client that falls 2 seconds behind (it doesn't read) is disconnected; the others go on. `devicectl audio` records a stream into an Ogg Opus, WAV or raw file.

## Sensors

The image's sensors HAL (`android.hardware.sensors` V3) has an accelerometer,
magnetometer, gyroscope, light, barometer, proximity and step counter, all
reading what the portal last set. Android fuses the first three into
gravity, linear acceleration, rotation vector, game rotation vector and
orientation, so compasses, tilt games and auto-rotation work from them.

| `sensor` | `values` | Unit | At boot |
|---|---|---|---|
| `accelerometer` | x, y, z | m/s², gravity included | 0, 9.81, 0 (upright, portrait) |
| `magnetic_field` | x, y, z | µT | 0, 22, -40 |
| `gyroscope` | x, y, z | rad/s | 0, 0, 0 |
| `light` | lux | lx | 300 |
| `pressure` | hPa | hPa | 1013.25 |
| `proximity` | distance | cm, 0 near, 5 far | 5 |
| `step_counter` | steps since boot | | 0 |

Axes are Android's: x to the right of the screen, y up, z out of it. The
accelerometer, magnetometer, gyroscope and barometer report continuously at
the rate the app asked for (100 Hz at most) and the others on change. A
gesture is a series of `sensors.set` calls: a shake is a few accelerometer
readings alternating ±15 m/s² on x, face down is `0, 0, -9.81`, a hand near
the screen is proximity `0`. `sensors.active` says which sensors an app
listens to, so the portal can stream a phone's motion only then.

## Location

`location.set` adds test providers for `gps`, `network` and `fused`,
enables location if it is off, and reports the point on all three once a
second until `location.clear`; call it again to move (a route is a series of
calls with `speed` and `bearing`). Apps see ordinary fixes (`isMock()` is
true for an app that checks).

## Device settings

`DeviceState`:

```json
{"location":{"latitude":52.52,"longitude":13.405,"accuracy":5},"battery":{"level":15,"plugged":"none"},"rotation":"auto",
 "locales":"ru-RU,en-US","timezone":"Europe/Berlin","hour24":true,"dark":false,"accent":"#6750A4","style":"TONAL_SPOT",
 "airplane":false,"wifi":true,"ready":true}
```

- `ready`: see [Readiness](#readiness) (feature `ready`).

- `device.battery` overrides what the battery service reports, the way
  `cmd battery set` does: `level`, which charger is `plugged`, whether it is
  `charging`; `powerSave` turns battery saver on or off. It stays until
  `device.batteryReset` or a restart.
- `device.theme`: `dark` is the system dark theme. `accent` is the seed of
  the Material You palette that SystemUI builds and gives to the system and
  to apps with dynamic colors; `null` takes it from the wallpaper again.
  `style` is one of `TONAL_SPOT`, `VIBRANT`, `EXPRESSIVE`, `SPRITZ`,
  `RAINBOW`, `FRUIT_SALAD`, `CONTENT`, `MONOCHROMATIC`, `NEUTRAL`.
- `device.time` can't move the clock: the container has no `CAP_SYS_TIME`,
  and the clock is the host's.
- `device.network` with `wifi: true` joins the simulated access point
  again.
- `device.locale` restarts Chromium: it kills its own process when the
  system locale changes, so every Chromium window on every display closes
  (and its pages leave `web.pages`); other apps keep their tasks. Each
  routed window that goes reports `browser.closed` with `reason:"gone"`;
  reopen them with `browser.open`.
- `device.animations` sets the window, transition and animator duration scales (Developer options' three settings, 0 turns them off, 1 is normal); `all` sets the three at once and a named one wins over it. They stay across restarts. `DeviceState` has them as `animations: {window, transition, animator}`.
- `device.sim` overrides the simulated SIM and mobile operator (`country` ISO-3166-1 alpha-2, 3-digit `mcc`, 2–3 digit `mnc`, `operator` name, `phoneNumber`, or `absent: true` for no SIM); omitted fields keep their current value and `reset: true` (or `null`/`""` per field) clears overrides back to the system timezone/locale mapping (`DeviceState` carries the current snapshot in `sim`).

## Browser per display

The system app is the default browser (`BrowserRouter`, the
`android.app.role.BROWSER` holder). A link an app opens reaches it in the
app's task, so on the app's display, and it hands the link to that
display's own Chromium window: created on first use as a separate
Chromium window (a document task with the URL, Chromium's `prefer_new`),
reused for later links as a new tab. Chromium's window on display 0 and
those of other displays stay where they are, and Back returns to the app
underneath. A link opened without an activity (from a service or the
application context) goes to the display where the calling app runs.
Custom Tabs open inside the calling app's task, on its display.

An app that names Chromium itself (`setPackage("org.chromium.chrome")`)
skips the router: Android then reuses Chromium's plain window, the one a
launcher icon opens, and moves it to the app's display.

Chromium takes 20 windows, or 5 when the machine has less than 6500 MB of
RAM, all displays and windows without a running activity together, and ends
one more at once. A new window therefore counts only once it has stayed for
0.7 s, and before it opens the windows used longest ago make room. An agent's
window opens only while two places (one of 5) stay free, and when the owner
takes one of these in Chromium itself, agents' windows give way about a second
later. `display.launch` with `activity` and `newTask` is for an agent a window
like any other, so that it counts. Only
these are ever closed for that: opened with `newWindow`, opened for an agent
(`as:"agent"`) or by a link on a Popcan display, not in front and not the
one the display's next link goes to. Everything else is the owner's: windows
from the launcher or Chromium's menu, those of links on display 0, those of a
plain `browser.open`, and any window the owner touches, types into or opens
a URL in, which an agent's window then becomes. When none may be closed, the
newest window on the display takes the URL; a display without one answers
`too_many_windows`.

Every display shows the same session of the browser unless `browser.open`
names another ([Browser sessions](#browser-sessions)). Event
`browser.opened {display, taskId, created, url, from?, session?}` reports each
routed link; `url` is the app's and untrusted. `browser.closed {display,
taskId, reason}` reports a routed window that went away, within a second:
`closed` after `browser.close` or `display.remove`, `gone` otherwise
(closed by the user, Chromium restarted or crashed, as after
`device.locale`).

### Browser sessions

Feature `browserSessions`. One set of cookies, sign-ins and history for the
whole phone, like the browser of a real one: windows on every display, links
from apps and `web.fetch` without a `session` use it. `session` in
`browser.open` (1 to 32 of `A-Za-z0-9_-`, not `display_*`) opens a separate
one, empty at first, which stays until it is removed; only opening a page
makes one. When the display's window belongs to another session, the page
opens in a window of its own there.

The three `browser.sessions.*` methods are refused to agents (`rejected`).

- `list`: `sites` are the hosts with a cookie, without the subdomains of one
  that is listed itself, never a cookie's name or value. `bytes` is the disk of
  the profile and its cache. A session without an open page is read from its
  files, which Chromium writes up to half a minute late. Profiles the phone
  still has from other times are listed too, such as `display_7`.
- `clear`: cookies, and the storage of every host with a cookie or in the
  history; without `site` the HTTP cache too. The history stays, and so does
  storage a site keeps inside another site. When the session has no open page,
  one opens for a moment on a display nobody sees. `not_found`: no such session.
- `remove`: names that don't exist count as gone. From the answer on nothing
  can use the session, and the same name opens an empty one. From browser
  1.1 on, a Chromium that has windows deletes its cookies and storage before
  the answer comes; when a window takes longer than 5 s to close, at the next
  occasion. The files go at once when Chromium has no window left, otherwise
  the next time it starts: Chromium keeps its profiles open while it runs.

## Web content

Feature `web`. The pages of Chromium and of WebViews that allow
debugging, read through their DevTools sockets inside Android by the
`popcan-web` helper ([cmd/popcan-web](../cmd/popcan-web/README.md)), with
no script injected into the page: content comes from one
`DOMSnapshot.captureSnapshot` (the DOM, which nodes are rendered, their
boxes and the current values of form fields) and is rendered by the
helper. Its socket `@popcan.web` is internal; clients use these methods.

A page id is `<browser>/<target>`: `browser` is the DevTools socket
(`chrome_devtools_remote` for Chromium, `webview_devtools_remote_<pid>`
for an app's WebViews) and `target` the DevTools target id. Every method
that reads one page takes `page` (`target` is accepted as an alias) and
`timeoutMs?=10000` (at most 30000). Results that carry content are capped
by `maxBytes?=1048576` (at most 8 MiB): text is cut at a UTF-8 boundary,
lists lose their tail, and `truncated` says so.

| Method | Params | Result |
|---|---|---|
| `web.pages` | `{display?}` | `{pages:[Page], unreachable:[browser], webviews:"all"\|"debuggable"}`: every page, or only those on `display` |
| `web.snapshot` | `{page, format:"html-clean"\|"markdown"\|"text"\|"links"\|"images", maxBytes?, main?=true, max?}` | `{page, url, title, format, content, bytes, truncated}`; for `links` and `images` `{…, links:[Link]}` / `{…, images:[Image]}` instead of `content` |
| `web.html` | `{page, clean?=true, maxBytes?}` | as `snapshot` `html-clean`; `clean:false` gives the serialized DOM (`DOM.getOuterHTML`, `format:"html"`) with scripts and all |
| `web.markdown`, `web.text`, `web.links`, `web.images` | as `web.snapshot` without `format` | as `web.snapshot` in that format |
| `web.dom` | `{page, maxNodes?=5000, hidden?=false, maxBytes?}` | `{page, url, title, root:DomNode, nodes, truncated}`: the body as a tree; `maxNodes` at most 50000 |
| `web.forms` | `{page, max?=500}` | `{page, url, title, forms:[Form], truncated}` |
| `web.navigate` | `{page, url, wait?=true}` | `{page, url, loaded}`: `http`, `https` or `about:blank`; `wait` waits for the load event |
| `web.fetch` | `{url, method?="GET", headers?, body?, session?, allowHosts, denyHosts?, maxBytes?=1048576, timeoutMs?=30000}` | `{status, url, headers, body, truncated}`: a request the browser sends without a page ([Requests without a page](#requests-without-a-page)) |
| `web.cookies` | `{page}` or `{site, browser?}`, `values?=true`, `name?` | `{origin, cookies:[Cookie], truncated}`: the cookies the page's URL would send, or every cookie of the site's host in that browser (`chrome_devtools_remote` by default) |
| `web.cookies.clear` | as `web.cookies` | `{origin, deleted}` |
| `web.storage` | `{page}` or `{site, browser?}`, `valueMax?=4096` | `{origin, localStorage:[{key, value, truncated?}], sessionStorage?, indexedDB:[{name, version, stores}], cacheStorage:[name], usage?:{bytes, quota, byType}, truncated}`; `sessionStorage` only for a page; IndexedDB without records |
| `web.storage.clear` | as `web.storage`, `types?` | `{origin, cleared}`: `types` from `local_storage`, `session_storage` (page only), `indexeddb`, `cache_storage`, `service_workers`, `file_systems`, `websql`, `cookies`, `shader_cache` or `all`; by default all but `cookies` and `shader_cache` |

- `Page`: `{page, kind:"chromium"|"webview", browser, title, url, package?, pid?, display?, displays?, windowId?, session?, attached?, visible?}`;
  `session` only when it is not the shared one ([Browser sessions](#browser-sessions)).
  `title` and `url` come from the page and are untrusted.
- `Link`: `{url, text, title?, rel?, visible, frame?}`; `Image`:
  `{url?, inline?, alt, title?, width?, height?, visible, frame?}`. URLs are
  absolute, without `javascript:` links or tracking parameters (`utm_*`,
  `fbclid`, `gclid`, …); `data:` URLs are cut to their header (`inline`).
- `Form`: `{action?, method?, name?, id?, standalone?, frame?, fields:[Field]}`;
  fields outside any form come as one `standalone` form. `Field`:
  `{tag, type?, name?, id?, label?, placeholder?, value?, valueOmitted?, checked?, required?, disabled?, readOnly?, multiple?, autocomplete?, options?:[{value, text, selected?}], visible}`.
  Passwords, one-time codes and card fields never carry a value
  (`valueOmitted`); `html-clean` leaves out their values and hidden inputs.
- `DomNode`: `{tag?, attrs?, text?, value?, checked?, box?:[x, y, w, h], hidden?, frame?, children?}`;
  `box` is in CSS pixels of the page. Without `hidden`, nodes that are not
  rendered are left out.
- `Cookie`: `{name, value?, domain, path, expires?, session, httpOnly, secure, sameSite?, size, partitioned?}`.
- `EvalState`: `{enabled, reason?, caller?, since?}`.

A `site` is read in the shared session. It is reached through any open page of that browser (Chromium
answers storage calls only on a page target); with none open in
that session, they fail with `not_found` instead of answering for another one.

### Requests without a page

Feature `webFetch`, only with a browser that can. `web.fetch` sends one
request with Chromium's own network stack and the cookies of a session, as a
page of that site would, and gives the answer without showing it anywhere.
`body` is base64 both ways, at most 512 KiB there and 1 MiB back
(`truncated`); `headers` come in lower case and without `Set-Cookie`.
`allowHosts` is required; it and `denyHosts` take names and `*.name`, which does
not cover `name` itself, and are checked again before every redirect. At most 4
at once, more wait. `timeoutMs` is at most 120000 and includes starting Chromium
when it isn't running: on a display of its own that no method lists. The
request ends when the caller closes its connection.

Errors:

- `bad_request`: not `https`, no `allowHosts`, or a header only the browser may set (`Cookie`, `Host`, `Origin`, `Referer`, `User-Agent`, `Sec-*`).
- `no_slot`: no such session.
- `host_refused`: the address or one it redirects to is not allowed, or leads into a private network.
- `timeout`: no answer in time.
- `too_large`: the request's body is too large.
- `network`: not reached, or the answer broke off.

`unsupported` without the feature. For an agent it follows the same rules as
the other `web.*` methods ([Reading the screen](#reading-the-screen)).

Content formats: `html-clean` keeps the document's structure and text
with an allowlist of attributes (links, image sources, alt, form
attributes, …), no scripts, styles, comments, event handlers or elements
that aren't rendered; same-process iframes become `<div data-frame>`.
`markdown` and `text` start at `main` (or a single `article`) and drop
navigation, headers, footers and asides when `main` is true, as the
reading view of the page; `main:false` keeps everything rendered.

Displays: a Chromium page's window is matched to a display by its size in
dp, then by the address bar each display's Chromium window shows (the
host); a page whose window is still ambiguous after that (displays of one
size showing the same host) has no `display`, rather than a guessed one,
unless its window is the only one left; a WebView's display is that of
its app's tasks
(`displays` when it has tasks on several). `webviews:"debuggable"` means
only WebViews whose app called `setWebContentsDebuggingEnabled(true)` or
is debuggable are listed; with `POPCAN_BUILD_TYPE=userdebug` WebView
enables debugging for every app (`"all"`).

Pages come only from sockets their browser serves: a socket named like
Chromium's or a WebView's but bound by another app is left out and listed
in `unreachable`, so an app can neither pose as a browser nor receive
navigations or clears meant for one.

Errors: `helper_unavailable` (popcan-web isn't running), `not_found`
(no such page or browser), `unreachable` (the browser's socket refused or
went away), `devtools` (the browser answered with an error), `timeout`,
`too_large` (a page over 400 000 nodes, or a reply over 16 MiB),
`bad_params`.

## Network routes

Any app can be sent through a route, a set of listener ports on the device's loopback that a sidecar sharing the container's network namespace provides (a proxy such as sing-box, a VPN client), or through a MITM listener, while every other app stays direct. Nothing changes in Android's view of the network: no VPN, no new interface. The root helper `popcan-net` ([cmd/popcan-net](../cmd/popcan-net/README.md)) keys kernel rules on the socket's uid; the system app turns packages into uids and tells it.

`Route`: `{id, tcp, udp?, dns?, proxy?}`

- `id` matches `[a-z0-9-]{1,32}` and isn't `direct`; at most 16 routes.
- `tcp`: every TCP connection of the app is REDIRECTed to `127.0.0.1:<tcp>` (`[::1]` for IPv6). The listener reads the original destination with `SO_ORIGINAL_DST` (`IP6T_SO_ORIGINAL_DST`).
- `udp`: every UDP datagram, DNS and QUIC included, is TPROXYed to `127.0.0.1:<udp>`; the listener needs `IP_TRANSPARENT` and reads the destination with `IP_RECVORIGDSTADDR`. This covers DNS an app sends from its own sockets (Chromium's own resolver, for one) and its lookups through Android's resolver: netd sends those from a socket it hands to the asking app's uid, and popcan-net matches that owner ([DNS steering](#dns-steering)), so they reach the listener addressed to the network's DNS server (the Wi-Fi network's `1.1.1.1` by default) like the app's own DNS.
- `dns`: used only when there is no `udp` or the kernel has no TPROXY. Then DNS (UDP and TCP port 53, the app's resolver lookups included) is REDIRECTed to `127.0.0.1:<dns>` and every other UDP datagram is rejected, so QUIC falls back to TCP. A route with neither rejects all UDP, so its apps' resolver lookups over UDP fail.
- TCP port 53 (the resolver's fallback for long answers) is REDIRECTed to `tcp` like any connection, unless the route uses `dns`.
- `proxy`: opaque to the device (at most 256 characters), echoed back so a MITM knows which upstream serves the apps on that route.

`Mitm`: `{tcp, ports?=[80,443], quic?="reject"}`. For an app with `mitm`, TCP to `ports` is REDIRECTed to `tcp`, UDP 443 is rejected (browsers fall back to TCP), and the rest follows its route.

A choice is `{route, mitm}` per uid, not per package: apps sharing a uid (`sharedUserId`) are chosen together, so `net.apps.set` refuses a `package` of such an app unless the call also gives `uid`, and the reply lists every package of each uid. Choices are stored by package (by shared user id for shared uids) and follow reinstalls, which give a new uid. The apps of the main user and of every clone profile are steered (`uid % 100000` in 10000 to 19999), each with its SDK sandbox (uid + 10000) and each profile's copy by its own choice (`user` in `net.apps.set`); root, system, the network stack, shell, the system app itself and every sidecar stay direct, so no listener loops into itself. Uninstalled packages keep their choice and are listed without `uid`. The choices of a clone profile are removed once Android has dropped the profile, whoever removed it.

Choices for apps that aren't installed (feature `pendingChoices`): `net.apps.set` with a `package` that isn't installed (and no `uid`) stores the choice, or changes the one left from before an uninstall, and it holds from the app's first packet once the package is installed. `null` for every field removes it. A malformed name is `bad_params`, as are more than 4096 stored choices; `uid` without an installed app is still `not_found`. When a package with its own choice turns up in a shared uid, that uid gets the stricter value of each field: any route over `direct`, `mitm:true` over `false`, `dns:true` over `false`, `decrypt:"always"` over `"window"`. Members without a choice count as the default unless the shared uid has a choice. Of two different routes the shared uid's own wins, then the first package by name. The next `net.apps.set` for that uid starts from the merged choice and replaces the packages' own.

`NetState`:

```json
{"available":{"redirect":true,"tproxy":true,"ipv6":true,"dns":true,"led":true,"timeout":true},
 "helper":{"connected":true,"applied":true},
 "routes":[{"id":"pl","tcp":7102,"udp":7202,"proxy":"socks5://127.0.0.1:7301"}],
 "mitm":{"tcp":8181,"quic":"reject"},
 "default":{"route":"direct","mitm":false},
 "newApps":"default",
 "dns":{"port":7053,"all":false},
 "apps":[{"package":"org.chromium.chrome","uid":10112,"packages":["org.chromium.chrome"],"route":"pl","mitm":true,"dns":false}],
 "degraded":[],
 "held":[{"package":"com.android.systemui","uid":10067,"user":0}],
 "privateDns":"off"}
```

- `available` is what the kernel takes, probed when popcan-net starts. Without `tproxy`, routes with `udp` are listed in `degraded` and behave as if they had only `dns`. Without `redirect`, a call that would steer an app fails with `unsupported` and changes nothing. `led` and `timeout` are the two guards that keep a TCP connection from a listener that isn't its app's ([popcan-net](../cmd/popcan-net/README.md#rules)): the check behind the redirects, and conntrack's time for closed connections, which popcan-net sets to 0. Steering works without either. `net.log` (feature `netLog`) returns what popcan-net said since it started, its start line and errors included. The same lines are in Android's log under the tag `popcan-net`, but only until other programs' lines push them out.
- Fail-closed: a steered app never falls back to direct. While a listener is down its connections fail; IPv6 is refused for steered apps when the kernel lacks IPv6 NAT or TPROXY.
- A new app is never direct by accident. App uids the device doesn't know yet get the default in the kernel rules, and nothing at all (every packet refused) while a stored choice of a package that isn't installed is stricter than the default; `newApps` (feature `pendingChoices`) is `reject` then and `default` otherwise. While it is `reject`, isolated processes get no network and lookups the resolver doesn't attribute to an app are refused, as while an app is on a route, since the package may start them before it is listed; clear or loosen choices for packages that won't come to end it. `packages.install` finishes after the new uid's own choice is applied, and a package it installs into an installed shared uid gives that uid its stricter choice before the install is committed; installs made elsewhere follow at the package broadcast.
- A clone profile's copy of an app follows its own choice, whatever the other copies do: on a route, everything it sends and its lookups take that route; direct, both stay as they were, also while another app or copy is on a route. While any app is on a route or `newApps` is `reject`, isolated processes of every profile get no network. A copy the device doesn't know yet is listed a moment after its install. Until then it gets no network when `newApps` is `reject`, when the default has a route or `mitm`, or when a [DNS listener](#dns-steering) is set while an app is on a route; with only a DNS listener set its lookups go there, and with neither it is direct, as the default says.
- Steering follows the app that owns a socket. A download Android makes for an app (`DownloadManager`) has sockets and lookups with the uid of the app that asked (feature `downloadsByApp`), so it follows that app's choice in every way: `net.owner`, sock_diag and the DNS listener name the app, a clone profile's copy by its own uid, and a changed choice cuts a running download as any connection of the app. The downloads provider (`com.android.providers.downloads`, shared uid `android.media`) sends nothing of its own; its choice says nothing about downloads.
- Android waits longer after each failed try of a download (30 s, then twice as long each time) and gives it up after the fifth. When an app becomes `direct`, the phone starts its waiting downloads at once. What a route's listener lets through changes unseen by the phone: a client that lifts a block there, or whose exit comes back, calls `net.downloads.retry` with the uids. A try that ended in a reset, a refused connection or without an address while its app is on a route, has `mitm` or waits for its choice is not counted towards the five (DECISIONS 161), so such a download waits, with a try about every 4 minutes, until it gets through or the app cancels it.
- SystemUI (`com.android.systemui`) fetches the sound of a notification, whose address another app names, with sockets of its own. While any app of any profile is on a route or `newApps` is `reject`, it gets no network and no lookups whatever its own choice, and `held` (feature `netHeld`) lists it. Nothing else in it needs the network. Otherwise it follows its own choice. URLs an app opens in Chromium use Chromium's choice.
- Only TCP and UDP can take a route. Everything else an app on a route sends, such as ICMP echo through a ping socket, is refused for IPv4 and IPv6, and so is everything isolated processes send while any app is on a route. Android's media server, which plays `rtsp://` for every app with sockets of its own, is refused in the same cases as isolated processes; a UDP socket an app got from the system for IPsec is refused when the app is on a route. ICMP errors the kernel sends and receives, path MTU discovery included, are unaffected. An app that is direct with `mitm` keeps ping.
- When an app's route changes, to another route, from direct to one, or from one to direct because its choice changed or its route was deleted, its open TCP connections and connected UDP sockets are closed: the app sees an aborted or reset connection, as after a change of networks, and connects again on its new path (DECISIONS 175). While the connections of a route that ends are being closed, about a tenth of a second, the app is refused everything, then it is direct. When `mitm` turns on, the connections to the MITM's ports and QUIC are closed. Connections of other apps, those to loopback or to the phone's own addresses, and those of a direct app that goes off the MITM stay open on the path they have.
- While any app is on a route, the phone tells its network only of the multicast groups it needs itself: mDNS, and those in which neighbours look for its IPv6 addresses. The kernel's report of a group doesn't say who joined it.
- While any app is steered, or a stored choice of a package that isn't installed is stricter than the default, Private DNS is `off` (Android's DNS-over-TLS connections belong to the network, not the app, so they would bypass the route); the previous mode comes back when everything is direct again. `privateDns` is Settings' `private_dns_mode` as stored: `off`, `opportunistic`, `hostname`, or `null` when it was never set, which Android treats as `opportunistic`.
- Choices are kept in the system app and in popcan-net's state, so they hold from the next boot's first app on. A set call made while popcan-net is down saves the change and fails with `helper_unavailable`; the change is applied when popcan-net connects. Rules the kernel refuses are tried again every 2 s; `helper.applied` is false until it takes them. After every change the resolver's cache is flushed.
- Android's DNS cache is per network, not per app: a direct app may get an answer an app on a route resolved, and its cache hits produce no packet at all.

`net.owner` answers which app owns a connection a listener accepted: `src`/`srcPort` is the peer the listener sees (the app's socket), `dst`/`dstPort` the original destination, all IP literals. It calls `ConnectivityManager.getConnectionOwnerUid` (a netlink sock_diag lookup; the app holds `NETWORK_STACK`) and returns `not_found` when the socket is gone or in TIME_WAIT, so look it up right after accept. `route` and `mitm` are the uid's current choice; a uid below 10000 is `direct`. A listener in the same network namespace can do the sock_diag lookup itself and map uids to packages from `net.uids` and its events, without a call per connection.

`popcan-net`'s own socket, `@popcan.net`, is internal: only root and the system app may connect.

### DNS steering

Feature `dnsSteering`. A sidecar can filter apps' DNS without carrying the rest of their traffic: `net.dns.set {port, all?=false}` names a DNS listener the sidecar provides on `127.0.0.1:<port>` and `[::1]:<port>` (UDP and TCP, plain DNS). popcan-net REDIRECTs the covered queries, UDP and TCP to port 53 whatever the server, to that port, and rejects the same sources' TCP and UDP to port 853 (DNS over TLS and over QUIC), so resolvers fall back to port 53. Nothing else of any app changes. The listener sees each query as from any client (TCP ones can read the server asked with `SO_ORIGINAL_DST`, UDP ones can't), and its answers reach the asker as if that server had sent them.

Android sends DNS two ways, and popcan-net tells both apart by the app that asked:

- **Resolver lookups** (`getaddrinfo`, `InetAddress`, most apps' DNS, Chromium's page loads): netd's resolver sends each from a socket it hands to the asking uid (`fchown`), so the socket's owner is the app, root or the system that asked. netd also tags those sockets with uid 1051 (`AID_DNS`) in its traffic-statistics map for every caller; that tag says only that a lookup came from the resolver.
- **Apps' own DNS sockets** (Chromium's own resolver, apps with a DNS library, raw port 53): these are the app's own sockets.

popcan-net matches both with a small BPF program in `ip` and `ip6` nat tables (`popcan_dns`): the socket's owner against the covered uids, and with `all`, for owners below 10000, netd's 1051 tag.

- Covered apps: every direct app (route `direct`, with or without `mitm`; the main user's and clone profiles' apps and their SDK sandboxes, as for routes) whose `net.apps.set` choice doesn't have `dns:false`, both kinds of DNS. `dns` is `true` when not set (`null`); `dns:false` exempts the app completely. An app on a route sends both kinds through its route ([Network routes](#network-routes)), never to this listener; a `dns` choice for it counts again once it is direct.
- `all:true` also covers every other resolver lookup: root's, the system's (system_server, the network stack). It never covers an app that is on a route or has `dns:false`.
- Never covered: DNS that root, the system, shell, the system app, popcan's helpers and the sidecars send from their own sockets (the sidecar's upstream queries never come back to its listener), and, without `all`, their lookups through the resolver. The system app is an app uid but is never steered, so its lookups stay direct too.
- `NetState.dns` is `{port, all}` or `null`; each app in `apps` has `dns`, true when its DNS goes to the listener now. `net.owner` adds the same `dns` for the connection's uid.
- `port:null` turns it off: DNS goes to the network's resolvers again; per-app `dns` choices stay stored and count again once a port is set. `net.reset` turns it off and clears them.
- Private DNS is `off` while anything is covered (as while any app is on a route), since Android's DNS-over-TLS connections belong to the network (uid 1051) and would bypass the listener; the previous mode comes back afterwards. After every change the resolver's cache is flushed.
- Fail-closed: a covered query never falls back to the network's resolvers. While nothing listens on the port, covered queries get ICMP port unreachable (UDP) or a reset (TCP), so those lookups fail; IPv6 queries are rejected when the kernel lacks IPv6 NAT. `available.dns` in `NetState` says whether the kernel takes the rules (REDIRECT, `xt_bpf` through nf_tables' compat match, and netd's socket tag map, which netd's BPF loader pins a few seconds into boot); without it `net.dns.set` fails with `unsupported`.
- The port is a listener port popcan-net knows, so app uids can't reach it directly ([App isolation](#app-isolation)); it stays guarded for the rest of the boot after it changes or is turned off.
- Android's DNS cache is per network, not per app: an app may get an answer from a lookup made before steering, by another app, by root or through another app's route, and a cache hit produces no query at all. The flush after each change starts from an empty cache. DNS over HTTPS an app does itself (port 443) is not DNS to the device and isn't covered.

Resolver lookups of routed apps (DECISIONS 64):

- Each app's resolver lookups follow its own route, so with apps on several routes at once every one resolves through its own location. The same per-route owner match puts them into the route's chains: UDP to the route's `udp` (TPROXY) or `dns` port, TCP to its `tcp` port (`dns` port for a route using `dns`).
- While any app is on a route and `all` is off, TCP and UDP to ports 53 and 853 from sockets the resolver owns itself (uid 1051: DNS over TLS, which is off then anyway, and lookups it can't attribute to a caller) are rejected rather than sent direct. With `all` they go to the DNS listener instead.
- Root's and the system's resolver lookups don't follow any route: they stay direct (or go to the DNS listener with `all`).
- Without `available.dns` (no `xt_bpf`) only apps' own DNS sockets follow their route; their resolver lookups go direct.

### Decryption windows

Steering an app to the MITM listener (`mitm:true`) never changes while a task runs, so connections are never stranded; what changes is whether the MITM decrypts them. The device keeps that decision and reports it, and the MITM asks at accept time (`net.owner`) or follows `net.changed`:

- `net.apps.set` items take two more fields. `decrypt: "always"|"window"|null` is the app's policy, `always` by default: with `window` the MITM should decrypt the app's connections only while a window is open and pass the others through untouched. `mitmUntil` (ms since the epoch, in the future, or `null`) ends the app's own `mitm` choice at that time: the device drops it (the app follows the default again), saves, re-applies the rules and sends `net.changed`, also after a restart of the system app.
- `net.mitm.window {packages|uids, durationMs}` opens a window for those apps' uids until now + `durationMs` (at most 30 minutes; call again to extend, `0` closes it). Windows live in the system app's memory: a restart of it closes them. Expiry sends `net.changed`.
- In `NetState`, each app with a uid also has `decrypt` (the policy), `decrypting` (true when it is steered to the MITM and the policy is `always` or a window is open), `mitmUntil?` and `windowUntil?`; `windows: [{uid, packages, until}]` lists open windows.
- `net.owner` adds the same `decrypt`, `decrypting`, `mitmUntil?` and `windowUntil?` for the connection's uid. A connection accepted while `decrypting` is false is one the MITM should tunnel as is.

### Runtime CAs

`ca.add` installs a CA certificate into user 0's added CAs (the user store, as Settings' "Install certificate" does) and approves it, so no "network may be monitored" notification appears. It acts at once for new TLS connections of apps that trust user CAs: Chromium, WebView, and apps whose network security config allows them (`<certificates src="user"/>`, or any app targeting API 23 or lower). Apps that trust only system CAs need `POPCAN_CA_CERTS`, which also writes the system stores and takes effect at boot (README, Certificates). A process that already cached its trust manager may need a restart (`apps.stop`).

`CaCert`: `{sha256, subject, issuer, notBefore, notAfter, hash, source}`: `sha256` of the DER, `hash` OpenSSL's old subject hash (the store's file name), `source` `boot` for CAs from `POPCAN_CA_CERTS`, which `ca.remove` refuses (`rejected`), and `runtime` otherwise. `pem` holds exactly one certificate with CA basic constraints (`bad_params`); at most 64 user CAs. CAs added at runtime stay across restarts until removed.

## App isolation

Apps must not reach what only the portal should: the sidecars' listeners and the container's own network. From before Android starts, popcan-net's table `inet popcan_guard` rejects (TCP reset, ICMP unreachable otherwise) connections from every app uid (apps, SDK sandboxes and isolated processes, of every user and work profile) to:

- every listener port popcan-net knows (each route's `tcp`, `udp` and `dns`, the MITM port, the [DNS steering](#dns-steering) port) on any of the device's own addresses, loopback included;
- the extra ports set with `net.isolation.set`, such as a sidecar's API port, on the same addresses;
- anything through the interfaces the container runtime created (every interface present before Android starts, such as `eth0` and `eth1`, and any `eth<N>` connected later) and anything in their subnets, except DNS (port 53) to the runtime's resolvers there;
- `169.254.0.0/16` (cloud metadata services such as `169.254.169.254`), always;
- the extra subnets set with `net.isolation.set`: the host's other addresses and the host's LAN, where the Popcan panel or other devices' published ports listen.

A route's or the MITM's listener port stays guarded for the rest of the boot after the route goes away, and a new one is guarded before any app is steered to it. A sidecar port that serves no route, such as its API, belongs in `ports` before it starts listening.

App uids can't listen on those ports either (feature `guardedBinds`), so no app takes a sidecar's place, and other apps' traffic with it, while the sidecar is down or before it starts: a bind of a guarded port, TCP or UDP, on any address, fails with `EPERM`, the ports are never picked as a client's source port, and an app already listening on a port when it becomes guarded has that socket closed. A UDP socket bound before its port was guarded gets an error and loses its peer but the kernel leaves it bound, and a TCP socket an app bound there without listening yet stays bound too and can still start listening, since only listeners can be closed and `listen` isn't checked, so set listener ports before starting apps, or pick ones no app holds (a route's `udp` is safe either way: only a transparent socket receives there). Root and the sidecars bind them as before.

Android's media server, which plays `rtsp://` for apps, is refused like an app, and so is UDP from sockets the system server opened, which it hands to apps for IPsec. Otherwise root, system, shell and the sidecars are not app uids and reach everything. The system app is an app uid and is guarded too; it talks to the helpers and the sidecar over unix sockets only. Apps keep the internet through Wi-Fi (or the Ethernet `uplink0`) and any loopback port not in the list.

`Isolation`: `{applied, error?, ports, extraPorts, extraSubnets, interfaces, subnets, dns, binds}`. `ports` is every port protected now, `extraPorts` and `extraSubnets` those from `net.isolation.set`, `interfaces` the container runtime's interfaces (recorded at boot, plus any `eth<N>` connected since; a disconnected one stays listed), `dns` its resolvers as recorded at boot, `subnets` every guarded subnet (the container's, `169.254.0.0/16` and the extra ones), `binds` whether app binds of `ports` are refused (false when the kernel doesn't take the BPF program). `applied:false` with `error` means the kernel refused the last rebuild; the previous table stays in place, and popcan-init stops the container if the first one fails, so the device never runs apps without it.

## UI tree

The system app reads screens through Android's accessibility tree, the
one UiAutomator, Appium and Maestro read, connected the way `uiautomator`
connects (a `UiAutomation` client, not an accessibility service in the
enabled list). It connects on the first `ui.*` call and disconnects five
minutes after the last one, or 15 seconds after it when a web page was read
or an app in `excludePackages` is in front of another display. `ui.watch` and
`ui.subscribe` hold it. Both are leases of 30 s, so a client that forgot about
them or is gone doesn't keep the reader connected; it is let go when the last
one ends, and the next call connects it again. When an app in
`excludePackages` comes to the front it lets go as soon as no read of another
display runs, whatever holds it, and comes back for the leases when the app leaves.
While [reading](#reading-the-screen) is `visible` and Popcan's accessibility
service is on, every `ui.*` call reads through that service instead. Chromium and WebView
build the page's tree only while an accessibility service is enabled, so
when a call meets an empty web view the app also enables its own empty
service (`app.popcan.device/.WebAccessibility`) and waits for the page;
it is removed from the enabled list when the client disconnects. From
then on the page is in the same tree, so one selector finds a native
button and a web button alike.

A page that nobody watches is not laid out again after a scroll or a
change (Chromium stops drawing while the display is idle), so `ui.tree`,
`ui.find`, `ui.wait`, `ui.act`, `ui.capture` and `ui.scrollTo` first wake
the display when it is idle and a web page runs anywhere, which takes
0.7 s, and then read every position anew. They wait at most 1.5 s for a page
to stop, and a hard fling takes longer. With feature `uiMoving` the answers of
`ui.tree`, `ui.find`, `ui.wait` and `ui.scrollTo` then have `moving:true`:
something on the displays asked about, a page or a list of an app, scrolled
less than 300 ms before the positions were read or while they were (1.2 s for a
page whose last step was a large one, since a busy phone draws it that rarely), or was
dragged in the last 5 s when the device had only just begun to listen. Ask
again until it is gone before you tap a point of your own, or use `ui.act` with
a selector, which waits until the element stands still. The field is left out
when nothing is known to move. An element of an app named by its `nodeId` is
used at once: only a page can be behind its tree.

An app may draw something new without telling Android's accessibility, as apps
built with Jetpack Compose do while no accessibility service is enabled. No
answer of these methods starts from what was read more than 1 s earlier, so a
wait finds such content about 1.1 s after it appeared at the latest, plus the
time of the reads. On a screen that takes more than a third of a second to read
as a whole the limit is three times what the last such read of that display
took, 5 s at most. What shows for less than that can be missed. Such a screen is
read as a whole that often, so a single call can take as long as the read: more
than 5 s for a view with 1500 children on a busy machine.

Android gives an app 5 s to answer for its elements, and what it does not answer
for is left out. The first look of `ui.wait`, or of the wait before `ui.act` and
`ui.capture`, that takes 5 s or more is not counted: the wait goes on for as
much longer than `timeoutMs`, and `gone` does not take that look for a proof.

Apps learn one after another that the screen is read. The first read after the
reader connected, for example after `off`, therefore waits until every app that
shows something on the displays asked about answers under a number that lasts:
about 0.1 s, 3 s at most when an app is busy. An app that takes longer is left
out.

With `brief` (feature `uiBrief`) the nodes of `ui.tree` come without `nodeId`
and without the node semantics of `uiBridge`, which the device then doesn't
collect: for a client that only looks for texts, ids and places.

The stream of `ui.subscribe` waits for nobody: a web view that has no page yet
is sent empty, and looked at again every 0.3 s for 1.5 s (5 s for the first
page). One that stays empty is left alone for 10 s.

`Node`:

```json
{"ref":"w42:0.1.3","role":"button","class":"android.widget.Button","name":"Войти","text":"Войти","id":"go",
 "package":"org.chromium.chrome","bounds":[96,640,984,768],"clickable":true}
```

- `ref` is the window id and the child path from its root. It stays valid
  while the window's structure does; when it doesn't, calls fail with
  `not_found` and the element has to be found again.
- `nodeId` (feature `uiBridge`) stays the same for as long as the view (or
  the web element) lives, whatever happens around it; see
  [UI bridge](#ui-bridge). `display` is the node's display.
- `bounds` is `[left, top, right, bottom]` in display pixels, cut to what the
  element's parents show of it. One that is scrolled out has no width or no
  height (`right` = `left` or `bottom` = `top`), and nothing to press.
- `role` is `button`, `textbox`, `checkbox`, `radio`, `switch`, `combobox`,
  `option`, `slider`, `progressbar`, `image`, `text`, `heading`, `link`,
  `list`, `document`, `group`, …: from Chromium's role for web content,
  from the class for native views.
- `name` is the accessible name: content description, else (for an editable field) the hint, else the text of the label that names it, else text, else hint; a field keeps its name when its value changes.
  `id` is the view's resource id (`app:id/login`) or the HTML `id`.
- Optional fields appear when they say something: `desc`, `hint`,
  `checked` (checkable nodes), `enabled:false`, `focused`, `selected`,
  `scrollable`, `editable`, `password`, `longClickable`, `visible:false`,
  and with feature `uiBridge` the [semantics](#node-semantics).
- The value of a password field never leaves the device: with feature
  `uiBridge` a node that is a password, or whose input type is one, has no
  `text`, only `textLength`, and its text is not its name nor matched by
  `text` selectors.
- `sensitive` (feature `agentCalls`): the app marks the view as sensitive for
  accessibility (`accessibilityDataSensitive`). A [call of an
  agent](#calls-of-agents) gets such an element without its content.
- `compact` drops nodes with no text, description, id or action and lifts
  their children; `children` nest. A tree stops at 5000 nodes
  (`truncated`).

`Window`: `{windowId, display, type, layer, bounds, title?, package?,
focused?, active?, nodes}`, `type` is `application`, `input_method`,
`system`, `accessibility_overlay`, `divider` or `magnification_overlay`.

`Selector`: any of `role`, `name`, `text`, `desc`, `id` (full or the part
after `:id/`), `class`, `package`, plus `clickable`, `checked`, `editable`,
`display`, `index` (the n-th match, from 0), `exact` (whole and
case-sensitive text instead of a case-insensitive substring) and
`visibleOnly` (default true). Prefer `role` and `name`: they survive
layout, id and class changes, the way Playwright's `getByRole` does.

A selector can also relate the element to others, each given as a nested
selector (at most 3 deep):

| key | |
|---|---|
| `has` | an element with a descendant that matches |
| `inside` | an element with an ancestor that matches; of the candidates, only those in the innermost such container are kept, so `{role:"image", inside:{has:{text:"Sale"}}}` is the image of the card that says "Sale", not every image of the page that also says it |
| `near` | an element within `maxDistance` px (default 300) of a match, nearest first |
| `above`, `below`, `leftOf`, `rightOf` | an element wholly on that side of a match (within `maxDistance` if given), nearest first |

Give at most one of the positional keys; `has` keeps only the innermost
matching containers too. Images are nodes like any other: role `image`,
named by `contentDescription` or the HTML `alt` (Chromium falls back to
the file name in `src`), present without a name too; what they show is
not in the tree, so find them by what surrounds them and look at them
with `ui.capture`. Chromium leaves out elements that mean nothing to
accessibility, such as plain `<div>` wrappers: a product card built of
them is not a node, its image and texts are siblings in the page, so on
the web `near` and the directions are the reliable relations, and
`inside` works where the card has a role (`<li>`, `<article>`, ARIA). A
text-only `<div>` has role `text`.

A press by `ref` or `nodeId` that needs a point (`tap`, and `click` or
`longClick` on an element that offers no such action) is `rejected` when the
element is scrolled out; use `showOnScreen` or `ui.scrollTo` first.

`ui.act` with a selector waits up to `timeoutMs` for a match that is
visible, enabled and whose bounds stayed the same for 100 ms, then acts:

| `action` | |
|---|---|
| `click`, `longClick` | the accessibility action on the node or its nearest clickable ancestor; a tap at the node's center when none takes it, or when the page has not named an action for the element yet (`via:"tap"`) |
| `tap` | a tap at the node's center; what the app shows over that point gets it, and the answer is the same |
| `setText`, `clear` | replaces the field's text with `value` |
| `focus`, `showOnScreen`, `scrollForward`, `scrollBackward` | |
| `accessibilityFocus`, `clearAccessibilityFocus`, `select`, `expand`, `collapse`, `dismiss`, `copy`, `cut`, `paste`, `contextClick`, `imeEnter` | the node's accessibility action of that name (feature `uiBridge`) |
| `setProgress` | sets a slider or other range to `progress` (a number in the node's `range`) |
| `setSelection` | selects `start` to `end` (default `start`, a caret) in an editable node |
| `nextAtGranularity`, `previousAtGranularity` | moves the cursor by `granularity` (`character`, `word`, `line`, `paragraph`, `page`); `extendSelection` selects as it moves |
| `custom` | the custom action `customId`, one of the node's `customActions` |

With feature `uiBridge` an element can be named by `nodeId` instead of
`ref` or a selector, and `ui.act` answers `nodeId` too; `ref` is left out
when the call named the element by a `nodeId` the device still had at
hand.

`ui.scrollTo` scrolls `container` (a `ref`), or the largest visible
scrollable node of the application windows, forward until a match is on
screen; lists and pages only hold the rows near the visible ones.

Where the tree says nothing (canvas, games, Flutter without semantics),
`display.screenshot` and coordinates remain. Screen text is the app's and
untrusted.

### Node semantics

Feature `uiBridge` adds to `Node` what a screen reader needs, each only
when it says something:

| key | |
|---|---|
| `actions` | the accessibility actions the node offers, by name: `click`, `longClick`, `focus`, `clearFocus`, `select`, `clearSelection`, `accessibilityFocus`, `clearAccessibilityFocus`, `nextAtGranularity`, `previousAtGranularity`, `nextHtmlElement`, `previousHtmlElement`, `scrollForward`, `scrollBackward`, `copy`, `paste`, `cut`, `setSelection`, `expand`, `collapse`, `dismiss`, `setText`, `showOnScreen`, `scrollToPosition`, `scrollUp`, `scrollDown`, `scrollLeft`, `scrollRight`, `scrollInDirection`, `pageUp`, `pageDown`, `pageLeft`, `pageRight`, `contextClick`, `setProgress`, `moveWindow`, `showTooltip`, `hideTooltip`, `pressAndHold`, `imeEnter`, `dragStart`, `dragDrop`, `dragCancel`, `showTextSuggestions` |
| `actionLabels` | `{action: label}`: what the app calls a standard action ("Open" for `click`) |
| `customActions` | `[{id, label?}]`: the app's own actions; run one with `ui.act` `custom` |
| `stateDescription`, `supplementalDescription`, `tooltip`, `containerTitle`, `paneTitle` | the texts Android has for them |
| `heading` | a heading |
| `invalid`, `error` | the field's content is invalid, and the error text when there is one |
| `liveRegion` | `polite` or `assertive`: changes are announced (`ui.announce`) |
| `inputType` | `text`, `uri`, `email`, `emailSubject`, `shortMessage`, `longMessage`, `personName`, `postalAddress`, `password`, `visiblePassword`, `filter`, `phonetic`, `number`, `decimal`, `numberPassword`, `phone`, `date`, `time` or `datetime`; `multiLine` for multi-line text |
| `required` | a field that must be filled |
| `expanded` | true or false for something that expands; from Android's expanded state, else from whether it offers `expand` or `collapse` |
| `checkedState` | `true`, `false` or `mixed` for checkable nodes |
| `accessibilityFocused` | holds accessibility focus |
| `important` | false for a node Android marks not important for accessibility (it is in the tree all the same) |
| `selection` | `[start, end]` of the text selection in an editable node that is not a password |
| `textLength` | the length of a password field's text, in place of `text` |
| `range` | `{type:"int"\|"float"\|"percent"\|"indeterminate", min?, max?, current?}` for sliders and progress |
| `collection` | `{rows, columns, selectionMode:"none"\|"single"\|"multiple", hierarchical?, itemCount?}` for lists, grids and trees |
| `collectionItem` | `{row, rowSpan, column, columnSpan, heading?, selected?, rowTitle?, columnTitle?}` |
| `labeledBy` | the `nodeId`s of the nodes that label it |
| `traversalBefore`, `traversalAfter` | the `nodeId` the app asks a screen reader to visit this node before or after, when it differs from tree order |

## UI bridge

`ui.subscribe {display}` (feature `uiBridge`) streams one display's tree
for a screen reader mirror: first a `ui.snapshot` of every window of the
display and its nodes, then a `ui.delta` at most once per `throttleMs`
(100 to 300, default 200) after something changed. Nodes are flat, in tree
order, and carry `windowId`, `parent` and `childIds` (the children's
`nodeId`s, in order) instead of `children`, and no `ref`, since a path
changes with every sibling added before it. A delta lists the nodes
`added` (in tree order) and `changed` whole, the `nodeId`s `removed`, and
the windows when they changed; a node whose children changed is in
`changed` with its new `childIds`. When a delta would carry most of the
display, the device sends a `ui.snapshot` instead. `seq` counts up per
display; a client that missed one subscribes again for a fresh snapshot.
A tree stops at 5000 nodes (`truncated`).

`nodeId` is `w<windowId>:<hex>`: Android's own id of the node in its
window, the view's accessibility id with the virtual child's id of a web
page or a custom view in the upper 32 bits, so it stays while the view
lives. Where Android doesn't give that id, it is `w<windowId>:h<hex>`, a
hash of the parent's `nodeId`, the class, the resource id and how many
earlier siblings share them: stable while nothing before it with the same
class and id comes or goes. Should two nodes still meet on one id, the
second gets `~2`, the third `~3`.

The subscription also sends what changes say on their own:

- `ui.announce`: Android announcements (`kind:"announcement"`,
  `assertive`), the text of a live region when it changes
  (`liveRegion`, with the region's `nodeId` and politeness, said once per
  change), and toasts (`toast`, `polite`). Android 16 deprecates
  announcements in favour of live regions and pane titles, so most apps
  speak through those.
- `ui.focus`: input focus (`input`) or accessibility focus
  (`accessibility`) moved, with the node.
- `ui.scrolled`: the last scroll position of each node that scrolled, just
  before the delta.
- `ui.paneTitle`: a pane (a sheet, a fragment, a dialog with a title)
  appeared, disappeared or changed its title.

Subscribing holds the reader connected like `ui.watch` does, unless
Popcan's accessibility service already reads the screen.

A subscription is a lease of `leaseMs` (30 s), since it is global and
outlives the connection that made it: a client renews it with
`ui.subscribe {display, renew:true}` well within that, every 10 s is
plenty. A renewal keeps the stream as it is and sends no snapshot (a
`throttleMs` in it still applies); on a display that isn't subscribed,
because the lease ran out or it never was, it subscribes and sends a
snapshot, so a client that missed renewals recovers by renewing. A
subscription not renewed in time is dropped without an event, and the
reader is let go at once when nothing else holds it, so apps stop seeing
an accessibility client soon after a server goes away. `ui.subscribe` and
`renew` both start a new lease; `on:false` ends it. While an app in
`excludePackages` is in front of any display, every subscription pauses:
it sends a `ui.snapshot` with no windows and `paused:{reason:"excluded",
package}`, lets the reader go so the app sees accessibility off, and sends
a fresh snapshot once the app leaves.

`ui.global {action, display}` runs a global action: through Popcan's
accessibility service while it is on and `display` is 0
(`via:"accessibility"`); otherwise `back`, `home`, `recents` and
`notifications` are keys on that display (`via:"key"`), and
`quickSettings`, `powerDialog` and `lockScreen`, which have no key, go
through the reader on display 0 (`unsupported` on other displays).

Everything in these events comes from apps and is untrusted text.

## Reading the screen

`A11yState` (feature `a11yMode`; the modes are feature `readingModes`):

```json
{"mode":"visible","excludePackages":["com.bank.app"],"bridge":false,"service":false,
 "reason":"excluded","package":"com.bank.app"}
```

| `mode` | Who reads | What an app can notice |
|---|---|---|
| `hidden` (default) | the reader of [UI tree](#ui-tree), connected while something uses it | that accessibility is on, while the reader is connected. Popcan is not in the list of enabled services, except once a web page was read: then `app.popcan.device/.WebAccessibility` is in it until the reader lets go |
| `visible` | Popcan's own accessibility service `app.popcan.device/.ReachService`, marked as an accessibility tool | the same all the time, and the service in the list, as with any screen reader |
| `off` | nobody | nothing: accessibility is off unless another service is on |

Android builds the readable screen only while apps are told that accessibility
is on. The device never tells an app anything else, so `hidden` means "not
listed" and not "undetectable".

With `off` every `ui.*` call is `reading_off` for the owner too, except
ending a `ui.watch` or `ui.subscribe` and the actions of `ui.global` that are
keys (`back`, `home`, `recents`, `notifications`); subscriptions end with a
`ui.snapshot` that has `paused:{reason:"off"}`. The reader lets go at once, and a
call that was reading then, an agent's `web.*` included, ends with `reading_off`,
never with a part of the screen; an action it had already done stays done. Text and sign-ins that need
the reader to find a field (`ime.commit` on a display without the editor,
`autofill.fill`) are `reading_off`, and so is `web.*` for an agent. Pictures
work. What an app marks as sensitive can then not be found, so **an agent's
pictures show it**; apps in `excludePackages` stay refused, on every display
as soon as one may show something. Android's own autofill, the editor's text
that a keyboard gets and page tools called by the owner (`web.*`) don't use
accessibility and go on.

While an app in `excludePackages` is in front of any display the service is
off and the reader lets go, once the reads that run have ended and whatever the mode, and [UI bridge](#ui-bridge)
subscriptions pause. The app sees accessibility off because it is off. Nobody
reads it, the owner's calls included: `ui.*` calls that read are `excluded`
while it has a visible task or window on the display they name (any, without
one), and so are `autofill.fill` and an `ime.commit` that needs the reader to
find the field. The owner's pictures and touches work. A call that reads another display
connects the reader until 15 seconds after it at most, which the app can notice. The list holds at
most 500 package names.

`bridge` says whether the service should be on now and `service` whether
Android has it connected; `reason` says why the bridge is off (`hidden`,
`off`, or `excluded` with that `package` in front). The device watches which
apps are in front of each display and sends `a11y.changed` when anything
in the state changes. Other accessibility services are never turned on by
the device ([Permission policy](#permission-policy)).

## Calls of agents

A request with `"as":"agent"` beside `method` (feature `agentCalls`) is one
the server makes for an agent or a skill; without `as` it is the owner's or
the server's own, and any other value is `bad_request`. For an agent the
device itself keeps to the list `excludePackages` of `a11y.set`, whatever its
`mode` is:

- `ui.*`, `input.*` and `display.screenshot` are `excluded` while an app of
  the list has a visible task or window on the display they name; without a
  display, on any. Input waiting for its turn is checked again when it comes,
  an answer that shows a screen again before it is sent.
- `ime.*` is `excluded` while an app of the list has the keyboard, with or
  without a text field, in the main profile or a clone, or shows on a display
  where the app with the keyboard shows. When Android names no such app or
  display, every display counts. A call is `rejected` when the keyboard went to
  another app after the check.
- Every method whose `package`, notification `key`, web page or folder under
  `Android/media` belongs to such an app is `excluded`, a `files.move` or
  `files.delete` of a folder around that one too; so is a `display.launch` whose
  `uri` leads to one.
- `web.pages`, `notifications.list` and `logs.read` leave out what belongs to
  such an app.
- `a11y.set`, `ui.subscribe`, `ui.views`, `ime.text`, `autofill.offer`,
  `autofill.respond`, `autofill.take`, `passkey.respond` and `browser.sessions.*` are
  `rejected`.

What an app marks as sensitive for accessibility is withheld from agents
in every `mode` that reads, with everything inside it: such a `Node` has `sensitive:true`, its
place, role, class, `id` and state, and no text, name, description, hint or
semantics; selectors by `name`, `text`, `desc` and `checked` don't find it,
and `copy` and `cut` on it are `rejected`. It is black in
`display.screenshot` and `ui.capture`, and so is an app's window that can't be
read; while it scrolls, or on a screen of more than 5000 elements, the picture
is `rejected`. Setting its text and pressing it work. A page is not searched for
such marks in pictures, and `web.*` reads the page of a web view whatever the
app marks.

The app learns nothing of this: accessibility is on or off for it as it is.

## Packages

The system app installs apps itself, from the files the portal uploads: a plain APK, the APKs of one package (base and splits), or a bundle as app stores and mirrors ship it. Nothing is modified or re-signed; Android's PackageInstaller gets the original APKs (DECISIONS 30).

### Upload socket: `@popcan.packages`

The same peer rule as `@popcan.device` (root, shell, system). One upload per connection:

1. The client sends a header line: `{"id":"game","name":"game.xapk","size":1234567}`. `id` matches `[A-Za-z0-9._-]{1,64}` and names the upload in `packages.*` calls; `name` (at most 256 characters) is shown back, never used as a path.
2. The server answers `{"ok":true}`, or `{"ok":false,"error":{"code","message"}}` and closes: `bad_params` (header, id, `size` outside 1 byte to 4 GiB), `busy` (16 uploads are kept already, or that id is being written or installed), `storage` (the size plus every unfinished upload plus 512 MiB would not fit).
3. The client sends exactly `size` bytes. They are streamed to a file in the system app's device-protected storage, never held in memory; anything after `size` is ignored.
4. The server answers `{"ok":true,"id","size","sha256"}` and closes. A connection that closes early or stays silent for 60 s loses its upload.

An upload with the id of a finished, idle one replaces it. A finished upload is kept 30 minutes after it was written or last used, then deleted; a successful install deletes it at once, a failed one keeps it for another try (with `downgrade`, say). Uploads don't survive a restart of the system app.

### Export

An installed app's APKs come out of the same socket (feature `packageExport`), so they can be installed again here or on another device:

1. The client sends `{"op":"export","package":"com.example.app"}`, with `"user":10` (feature `appUsers`) for a clone profile's copy. An upload's header has no `op` (or `"op":"upload"`).
2. The server answers `{"ok":true}` plus `PackageExport`, or an error and closes: `bad_params`, `not_found` (not installed), `busy` (4 exports run already), `internal` (an APK can't be opened).
3. The server sends the files' bytes back to back in the order of `files`, exactly `size` bytes each.
4. The server sends `{"ok":true,"sha256":[…]}`, the SHA-256 of each file in the same order, and closes. A client that reads nothing for 60 s loses the connection.

`PackageExport`:

```json
{"package":"com.example.app","versionCode":12,"versionName":"1.2","signers":["3f1c0e0b9d5a7e2c4b6a8d0f1e3c5a7b9d1f3e5c7a9b1d3f5e7c9a1b3d5f7e9c"],
 "files":[{"name":"base.apk","size":5242880},{"name":"split_config.arm64_v8a.apk","split":"config.arm64_v8a","size":1048576}],"bytes":6291456}
```

The files are the APKs Android installed, byte for byte: `base.apk` and one `split_<split>.apk` per installed split (`split_<index>.apk` if the split name has characters outside `[A-Za-z0-9._-]`), never re-signed. To install them again, upload each file as its own upload and call `packages.install {uploads:[…]}` ([several uploads](#formats)); the usual checks apply, so an installed copy accepts them only with the same signer. OBB files and the app's data are not part of an export ([App data](#app-data) copies the data). `packages.export` on `@popcan.device` returns the same `PackageExport` without the bytes.

`signers` (feature `packageSigners`, also in `packages.list` items and `PackageInfo`) holds the SHA-256 of each current signing certificate (its DER encoding, what `apksigner verify --print-certs` prints), lowercase hex, the same for an uploaded APK and for the installed package; the certificate microG shows other apps ([Bundled services](#bundled-services)) doesn't change it; `signerLineage` lists the certificates of a rotated key (APK Signature Scheme v3), oldest first and the current one last, and is absent when the key never rotated.

A store may name either. Google Play's `certSha256` of an app whose key rotated can be the old certificate or the new one, so compare it with `signers` and `signerLineage` together: a listed app matches when one of Play's digests is in either list, and is another build only when none is.

### Formats

The format is detected from the content, never from the file name:

| Upload | Detected by | Installed |
|---|---|---|
| APK | a ZIP with `AndroidManifest.xml` at the root | itself |
| several uploads | each one an APK | one package: exactly one base and its splits |
| XAPK (APKPure) | `manifest.json` at the root | the `*.apk` at the root; OBB files from `expansions` and `Android/obb/<pkg>/*` |
| APKS (bundletool, SAI) | `toc.pb`, or APKs at the root, in `splits/` or `asset-slices/` | those APKs; `standalones/` (pre-Lollipop) are ignored |
| APKM (APKMirror) | `info.json` at the root | the `*.apk` at the root; the old encrypted APKM is refused as `invalid` |

Every APK's manifest is read with the framework's own binary XML parser (package, split name, `configForSplit`, `isFeatureSplit`, `versionCode`, `splitTypes`, `requiredSplitTypes`, `minSdkVersion`), the base with `PackageManager.getPackageArchiveInfo` (label, version, permissions, signing certificates). An archive holds at most 20000 entries, 256 APKs and 64 OBB files, and no entry may expand beyond 4 GiB.

### Choosing splits

With `splits:"device"` (the default) the base and every feature split and asset pack the bundle has are kept, and of each module's configuration splits (`config.*`, `<module>.config.*`):

- ABI: the first of `Build.SUPPORTED_ABIS` the module has a split for; none matching fails the install as `incompatible`.
- Density: the smallest at or above the screen's density, else the largest.
- Language: those of the system locales, plus English.
- Anything else (texture formats, device tiers): kept.
- A split type some kept APK requires (`requiredSplitTypes`) and no kept APK provides brings back every split providing it.

`splits:"all"` installs every APK. `packages.info` lists what was chosen and skipped, with the reason (`abi`, `density`, `language`).

### Checks and install

Before the PackageInstaller session the device checks, and fails with the code in brackets: one base and consistent package name and `versionCode` across splits (`invalid`); `minSdkVersion` not above the device's API level and native code for one of its ABIs (`incompatible`); a signature at all, and one the installed version accepts (`hasSigningCertificate`, so rotated keys pass) (`signature`); no lower `versionCode` than the installed one unless `downgrade` (`downgrade`); no installed version when `replace` is false (`conflict`); free space for the chosen APKs and OBB files plus 512 MiB (`storage`). The system app refuses to install or uninstall itself.

The session is a full install with install reason `user`, package source `other` (so Android's restricted settings for sideloaded apps don't apply) and no user action; `testOnly` APKs are allowed, and with `grant` the permissions the [permission policy](#permission-policy) would grant are granted in the session itself (`setPermissionState`), restricted ones (SMS, call log, background location) allowlisted; the policy's other steps run right after the commit, before `packages.installed`. Only permissions whose protection is `dangerous` without the `development` or `appop` flag count, so development and signature permissions an app asks for (`WRITE_SECURE_SETTINGS`, `READ_LOGS`, `DUMP`, `SYSTEM_ALERT_WINDOW`, `FAKE_PACKAGE_SIGNATURE`…) are never granted by an install. The system app does not ask to become the update owner, so other installers can still update the app. `downgrade` asks Android to accept a lower `versionCode`, which it does for the system app alone. One install runs at a time; up to 8 wait, more are refused with `busy`.

`packages.failed` codes, from the device's own checks or from the PackageInstaller status (refined by the legacy `INSTALL_FAILED_*` code; `blocked` also means an APK signed with the platform's own key, or with a `sharedUserId` of `android.uid.*`): `invalid`, `incompatible`, `signature`, `downgrade`, `conflict`, `storage`, `blocked`, `aborted`, `timeout`, `failed` (any other failure), `internal`. `message` is for logs.

OBB files are written after the install to `/sdcard/Android/obb/<package>/`, which vold then gives to the app's uid (group `ext_obb_rw`), as when the app writes them itself. If that fails the app stays installed and `packages.failed` carries `installed:true` and code `storage`.

`PackageInfo` from `packages.info`:

```json
{"format":"xapk","package":"com.example.game","label":"Example Game","versionName":"2.1","versionCode":2100,
 "minSdk":26,"targetSdk":35,"abis":["arm64-v8a"],"permissions":["android.permission.INTERNET"],"bytes":184320000,
 "splits":{"chosen":[{"name":"com.example.game.apk","size":180000000},{"name":"config.arm64_v8a.apk","split":"config.arm64_v8a","size":4000000}],
           "skipped":[{"name":"config.armeabi_v7a.apk","split":"config.armeabi_v7a","size":3500000,"reason":"abi"}]},
 "obb":[{"name":"main.2100.com.example.game.obb","size":1500000000}],
 "installed":{"versionCode":2000,"versionName":"2.0","signatureMatch":true},
 "signers":["3f1c0e0b9d5a7e2c4b6a8d0f1e3c5a7b9d1f3e5c7a9b1d3f5e7c9a1b3d5f7e9c"],
 "problems":[]}
```

`problems` lists what would fail the install with these uploads (`replace` and no `downgrade` assumed). `label`, `name`, the package name and the permissions come from the uploaded files and are untrusted display text.

`packages.uninstall` removes the app for the user (`keepData` keeps its data and cache, as `pm uninstall -k`) and fails with `not_found` when it isn't installed. Called again without `keepData` on an app uninstalled with it, it deletes the kept data. Any app can be removed, whoever installed it. For a system app Android decides what that means (removing its updates, or hiding it for the user).

With clone profiles (feature `packageUsers`) an app can be there for some users only. `packages.list` without `allUsers` and `packages.uninstall` without `user` mean the main user, so an app that only a profile has is missing from the one and `not_found` for the other: list with `allUsers`, uninstall with that `user`. Uninstalling for a profile leaves the app to the others; **uninstalling for the main user removes it from every clone profile too**, which is Android's rule for clones. Versions and signers belong to the phone, not to a user: `packages.info` and the checks above look at the installed version whoever has it, except `replace:false`, which asks about the main user. Without `user`, `apps.icon`, `apps.colors`, `apps.permissions`, `apps.access`, `apps.sizes` and `packages.export` mean the main user too; with feature `appUsers` they take the profile's `user` and find an app that only a profile has ([Profiles](#profiles)). A device without `appUsers` can't: take that app's icon and name from `store.details` there.

### App compilation

With feature `dexopt` the server decides when apps are compiled. `packages.dexopt` starts the job Android itself would run at night on an idle, charging phone (`pm bg-dexopt-job`): Android picks the apps by how they were used, compiles what their profiles call hot, downgrades unused apps when storage is low and deletes obsolete compiled files. A device like this one is never idle, so the job is not scheduled at all (`pm.dexopt.disable_bg_dexopt`) and runs only when asked.

The job can take minutes and most of the processor. Apps keep running meanwhile, and what is already compiled is kept when the job is cancelled or the device stops. `startedAt` and `endedAt` are ms since the epoch and `result` is the last job's, both forgotten on a restart; `failed` says nothing about single apps, whose failures Android only logs. Errors: `helper_unavailable` while popcan-web is not running.

`packages.dexopt.cancel` always asks Android to stop, also when no job is known: if popcan-web itself restarted during a job, Android compiles on while `state` answers `running:false` with no `result`. A server that sees that, or that lost the answer to `packages.dexopt`, sends a cancel to be sure. A job that has not ended after 2 hours is stopped and ends as `failed`.

## Bundled services

The image carries three apps in `/system/priv-app`: microG's GmsCore (`com.google.android.gms`) and its Play Store stand-in (`com.android.vending`), both from popcan-app/services, and Popcan Store (`app.popcan.store`). On a phone whose owner never agreed they are off: disabled for every Android user, with no process, no foreign certificate and no traffic, from the first boot on, also after an image upgrade over old data and in a new clone profile.

> **The portal must have the owner's word before `services.configure` turns anything on.** microG talks to Google for the phone, and Popcan Store downloads apps from Google Play; both are the owner's choice and may be against Google's terms.

`services.configure {microg:true}` makes, as one step: GmsCore and the stand-in enabled for the main user and every clone profile, Google's certificate shown for these two (below), at once and without a restart, their battery use `unrestricted`, the push mode of `device.gcm`, and microG's location permission unless somebody changed it on the phone. A clone profile made or started later gets the same before it runs. `{store:true}` enables Popcan Store for the main user only; it runs there and installs for any user ([Popcan Store](#popcan-store)).

`false` disables the packages for every user, takes the certificate back, stops their processes, also those of a profile that is being removed (the reply comes after the last one is gone, `timeout` if one stays, with the packages off), drops the push connections kept for sleeping clones, sets the push mode they see to `off` and their battery use back to `optimized`. Their data and the Google accounts stay for the next time.

- **Atomic.** If one part fails, what the call was turning on is off again and the call fails; what it was turning off stays off. `services.changed` comes then too if something did change.
- **Idempotent.** The same call again repairs what drifted and changes nothing else; `services.changed` comes only with a change.
- **The certificate.** Apps accept microG only if Android reports Google's certificate for it. While microG is on, `getPackageInfo` and `getInstalledPackages` report the certificate the two packages name in their `fake-signature` meta-data, in `signatures` and `signingInfo`, to every caller except the system app; `signers` in this protocol is always the real one. It holds for the image's own copies of these two packages only: no other app can get it, whatever it declares or is granted, and there is no switch. `checkSignatures`, `hasSigningCertificate`, signature permissions and shared uids keep using the real certificate. There is no attestation, Play Integrity or root hiding.
- **Kept.** The word is written to disk before anything starts, survives a restart and an image upgrade, and is checked at every start. Nobody else can switch the three packages: `apps.enabled.set` answers `rejected`, and Android ignores Settings, other apps and the shell.

`ServicesState`: `{microg, store, push, versions}`. `push` is the mode in force: `off` while microG is off, otherwise what `device.gcm` chose (`real` by default). `versions` maps the three package names to the installed version names. Without the feature both methods answer `unsupported`.

## Popcan Store

`store.*` searches Google Play, looks for updates and installs apps, through the bundled Popcan Store (`app.popcan.store`). The store speaks to Google and downloads; the system app checks what it hands over and installs it. The two exchange messages only, over the store's published protocol.

Every method is `rejected` while the store is off (`services.configure {store:true}` turns it on) and `unsupported` on an image without it. Switching the store off ends every install under way with `store.failed` and code `rejected`; only one that Android already has (`committing` and later) is finished.

Everything a store reply says about an app was written by strangers: names, prices, descriptions and addresses are untrusted display text. The device drops control characters and cuts each text to the lengths below; `description` and `changes` may hold HTML, which the client must not render as it is. Addresses are `https` and at most 2048 characters, or empty; fetch them from the server, not from the owner's browser, if the owner's address should stay private.

**Use a connection of its own.** Replies on a connection come in request order, and a lookup waits for Google: normally a second or two, up to 90 seconds, `store.updates` up to 4 minutes. Calls sent after it on the same connection wait as long. `store.install`, `store.cancel` and `store.installs` answer at once.

### Modes

A phone starts with mode `none`, and lookups and installs then fail with `mode_required`.

| Mode | Meaning |
| --- | --- |
| `none` | signed out: the store deletes its tokens and contacts nobody |
| `anonymous` | no account; free apps only |
| `microg` | an account microG has on the phone; needs `services.configure {microg:true}`, otherwise `rejected` |
| `manual` | an account the owner signs in to on Google's own page, inside the store |

`StoreAuth`:

```json
{"mode":"microg","account":"owner@example.com","accounts":["owner@example.com"],"signIn":{"state":"idle"}}
```

- `account` is the one in use and missing when there is none; `accounts` (at most 16) are microG's accounts on the phone. Addresses appear only here, never in events or the log.
- `signIn.state` is `idle`, `open`, `exchanging`, `done` or `failed`, the last with `signIn.error`, one of the [codes](#store-errors).

`store.auth.select` takes `account` for `microg` (needed when there are several, else `account_required`; `account_unknown` if microG lacks it) and `manual` (the address the owner wants), `signIn:true` for `manual` to sign in anew although the store has an account, and `display` (a `display.create` one or 0, `not_found` otherwise) for the page it may have to show.

Without `action` in the reply the mode is selected; `anonymous` contacts nobody until the first lookup. With one, the page is already on `display` and `status` still shows the old mode:

- `consent`: microG asks the owner for permission. After the owner's answer call `store.auth.select` again with the same parameters.
- `sign_in`: Google's sign-in page. Call `store.auth.status` once a second until `signIn.state` is `done` (the mode is now `manual`) or `failed`. The page works once and for 15 minutes; another select closes it. The password is typed into the page and never passes through this protocol.

A later lookup that fails with `sign_in_required` or `consent_required` means the token no longer works: select the mode again, for `manual` with `signIn:true`.

### Looking up

`store.search` takes a `query` of 1 to 200 characters, without control characters and not only spaces, and returns up to 50 apps. `next`, when there is one, is the `page` of the following call with the same query; it is opaque, at most 4096 characters. `store.details` keeps the order asked, without repeats; `missing` are packages Play doesn't show to this phone.

`StoreApp`:

| Key | Type | Content |
| --- | --- | --- |
| `package` | string | |
| `name`, `developer`, `versionName`, `updated`, `category` | string | display text, at most 120 characters, may be empty |
| `summary` | string | at most 500 characters |
| `icon` | string | address, or empty |
| `rating`, `ratings` | number | 0 to 5; how many ratings |
| `free`, `price` | bool, string | `price` is display text, at most 64 characters |
| `available`, `restriction` | bool, string | `restriction` is empty when available, else a word for the reason, at most 64 characters; an unavailable app can't be installed (`not_supported`) |
| `versionCode` | number | 0 when unknown; such an app can't be installed yet |
| `size` | number | bytes, 0 when unknown |
| `certSha256` | [string] | details only: the signing certificates Play names, lower-case hex, at most 16 |
| `libraries` | [{package, versionCode}] | details only: static libraries the app needs, at most 16 |
| `description`, `changes` | string | details of one package only: at most 8000 and 2000 characters |
| `screenshots` | [string] | details of one package only: at most 16 addresses |
| `downloads`, `downloadCount` | string, number | feature `storePage`: how often the app was installed, rounded down: Play's short text without a plus sign (`1M`), at most 32 characters, and the number |
| `ads` | bool | feature `storePage`, details of one package only: whether Play marks the app as containing ads |
| `inAppPurchases` | string | feature `storePage`, details of one package only: the price range, display text, at most 120 characters |
| `ageRating` | {title?, reason?, description?} | feature `storePage`, details of one package only: `title` (`PEGI 3`) at most 120 characters, `reason` (the rating board's warnings) and `description` (what users can do) at most 500 each |
| `stars` | [number] | feature `storePage`, details of one package only: exactly five counts, the ratings that gave one star to five |
| `contact` | {email?, website?, address?, phone?} | feature `storePage`, details of one package only: `email` at most 254 characters, `website` a link, `address` at most 500 characters in lines, `phone` at most 40 |
| `privacyPolicy` | string | feature `storePage`, details of one package only: a link |
| `permissions` | [string] | feature `storePage`, details of one package only: at most 200 permission names the app declares (`android.permission.CAMERA`) |
| `dataSafety` | object | feature `storePage`, details of one package only: what the developer declared to Google, unchecked; see below |

So ask for an app's page with one package, and for a list with many.

**A page key is absent when Play says nothing about it**, and so is a key inside `ageRating`, `contact` and `dataSafety`; an app without `inAppPurchases` has none Play knows of. A device without `storePage` (its Popcan Store is 0.1.0) never sends them, whatever Play knows. A link (`website`, `privacyPolicy`, `accountDeletion`, `dataDeletion`) is an `http` or `https` address of at most 1024 printable ASCII characters without quotes, angle brackets or backslashes; any other value is left out. A link can lead to any host: show it before opening one.

`dataSafety`:

```json
{"shared":{"title":"No data shared with third parties","items":[]},
 "collected":{"title":"Data collected","description":"Data this app may collect",
  "items":[{"category":"Location","name":"Approximate location","purpose":"App functionality","optional":true}]},
 "security":[{"title":"Data is encrypted in transit"}],
 "accountDeletion":"https://example.com/delete-account","dataDeletion":"https://example.com/delete-data"}
```

`shared` and `collected` hold up to 64 `items` each; `items` and `optional` are always there. A section with a title and no items means the developer declared nothing of the kind; an absent section means Play has no answer. `security` has up to 16 entries. Titles, categories and names have at most 120 characters, purposes 300, descriptions 500. The descriptions may contain Google's HTML, like `description` and `changes`.

`store.reviews` (feature `storePage`) reads one page of an app's reviews from Play, in every mode but `none` and without the account: `sort` is `helpful` (Play's order, the default) or `newest`, `page` the `next` of the previous call for the same package and `sort` (opaque, at most 4096 characters). Up to 20 reviews come per page; `next` is absent on the last. An app without reviews, and one Play doesn't know, give an empty list. `StoreReview`:

```json
{"stars":4,"author":"Example reader","time":1700000000000,"text":"Useful every day","version":"1.2","helpful":12,
 "reply":{"text":"Thank you","time":1700000100000}}
```

Only `stars`, 1 to 5, is always there. `author` (the public display name) and `version` (the app version the author had) have at most 120 characters, `text` and `reply.text` (the developer's answer) at most 2000 and may hold line breaks; `time` is Unix milliseconds; `helpful` counts the people who found the review helpful; `reply` is there only with a text. Everything in a review is untrusted display text from strangers. A device whose store is older answers `store.reviews` with `unsupported`; a malformed answer of the store (a review without valid `stars`, more than 20 reviews, a `next` that isn't a string) is `internal`, the whole page refused.

`store.updates` compares what is installed with what Play offers. Without `packages` it checks every app that isn't part of the image, of every user; with it (at most 500) only those, and names nobody has installed are left out silently. `checked` counts the packages asked about, `missing` are those Play doesn't know, and `truncated` is true when more than 500 were installed and only the first 500 by name were checked. `StoreUpdate`:

```json
{"package":"com.example.notes","name":"Notes","icon":"https://…","versionCode":12,"versionName":"1.2","size":7298875,
 "updated":"Dec 14, 2026","free":true,"certSha256":["c6db…"],
 "installed":{"versionCode":11,"versionName":"1.1"},"users":[0,10],"signerMatch":true}
```

`signerMatch` is false when the installed copy isn't signed with a certificate Play names, as with an app from another source: `store.install` will normally fail with `signature`, and then only uninstalling the app first helps. It can still succeed when the developer changed the key and the new APK proves it, so try the update before you offer to uninstall.

At most 3 lookups (`search`, `details`, `reviews`, `updates` and the selects that ask Google) run at once, one more is `busy`.

### Installing

`store.install` installs or updates one app, always the version Play offers now:

- `versionCode`: the one from `store.details` or `store.updates`. If Play offers another by the time the install starts, it fails with `outdated`; look the app up again.
- `users`: who gets it, the main user (0) and clone profiles (`profiles.list`), running or not. An app for a profile only is never there for the main user, not for a moment. A phone has one version of an app, so users who have it already are updated with it, listed or not. Leaving `users` out updates the app for those who have it, and is `bad_params` when nobody does. An unknown user is `not_found`.
- `expectedSigners`: SHA-256 digests of signing certificates, 1 to 16, 64 lower-case hex digits: what the owner saw and agreed to. The APK must be signed by one of them, now or earlier in its signing lineage.
- `grant`: as in `packages.install`, the permissions the [permission policy](#permission-policy) grants at an install, for each of the `users` who get the app now. Users who had it keep their permissions, a refusal in Android's own dialog included, and get what the policy grants for the new version; with `false` nobody gets anything.
- `id`: 1 to 64 characters of `A-Za-z0-9._-`; left out, the device makes one.

Packages of the image (microG, its stand-in, Popcan Store, the system app) are `blocked`. One install runs at a time, also against `packages.install`; up to 8 wait, and `queued` says how many do. `busy` comes when the queue is full, or an install with that `id` or of that app is under way. Nothing here survives a restart of the system app or the phone: the install is over without an event, its files are deleted, and the app is either completely installed or unchanged, except that a restart during `linking` or `obb` leaves the new version without some of the `users` or its OBB files: install it again with the same `versionCode`, which adds the missing users without a download. After a reconnect compare `store.installs` with what you started.

Stages, in `store.progress` and `store.installs`:

| Stage | Meaning |
| --- | --- |
| `queued` | waiting (only in `store.installs`) |
| `resolving` | asking Play what it offers |
| `downloading` | the store downloads; `bytes` and `total` |
| `copying` | the system app takes the files over and checks their size and hash; `bytes` and `total` |
| `inspecting` | package, version and signers are checked |
| `writing` | into Android's install session; `bytes` and `total` |
| `committing` | Android installs; from here on it can't be cancelled |
| `linking` | the other users get it |
| `obb` | expansion files are written; `bytes` and `total` |
| `installed`, `failed` | ended (only in `store.installs`, `failed` with its `code`) |

`total` is missing or 0 while unknown. Events can be missed by a client that was away; `store.installs` (`{id, package, versionCode, users, stage, bytes?, total?, code?}`, the last 16 ended ones included) always has the state.

When a user only lacks an app that the phone already has in that version, nothing is downloaded: the stages are `resolving` and `linking`, and `store.installed` has no `splits`.

`store.installed` gives the `users` who have the app now, `splits` as `packages.installed` does, `obb` as the number of expansion files, `previous` as the version that was replaced (missing for a new app and when only users were added) and `ms` as the time from the start of its turn. `store.failed` with `installed:true` means that Android has the app for `users`, but linking it to another user or writing its OBB files failed.

`store.cancel` is `not_found` for an install that ended or never was, and `rejected` once Android has it (`committing` and later). `store.failed` follows within a second or two, also while Play doesn't answer, unless a `packages.install` has to finish first; until then the same app is `busy`.

What is checked, whatever the store says:

- each file's size and SHA-256 (SHA-1 for an OBB that Play gives no better hash for) against what the store announced (`integrity`), at most 128 files, 4 GiB each, 8 GiB together, with 512 MiB left free (`storage`);
- package and `versionCode` of every APK, the base APK first (`invalid`), and the [checks](#checks-and-install) every install gets;
- the signer: a new app must be signed by a certificate Play names for it, an installed one must keep its signer or have it in the new APK's signing lineage, and `expectedSigners` must hold when given (`signature`);
- never a downgrade, also not against an app that only a profile has (`downgrade`).

All splits go into one session. The installer on record is `com.android.vending`, for every user, with package source `store`, whether microG is on or off.

Apps with OBB files can only be installed for the main user; with other users they are `unsupported`. Paid apps need an account that owns them (`not_owned`).

### Store errors

Besides the common codes a `store.*` reply, `store.failed` and `signIn.error` can have:

| Code | Meaning |
| --- | --- |
| `mode_required` | the mode is `none` |
| `account_required`, `account_unknown` | name one of `accounts` |
| `consent_required` | select `microg` again; the page comes up |
| `sign_in_required` | the token no longer works; select the mode again |
| `sign_in_failed` | Google refused the sign-in |
| `not_found`, `not_supported`, `not_owned` | no such app; not for this phone or country; paid and not owned |
| `outdated` | Play offers another version now |
| `rate_limited`, `network`, `upstream` | Google limits requests; can't be reached; answered something unexpected |
| `integrity`, `too_large`, `storage` | a wrong size or hash; over a cap; no space |
| `cancelled` | `store.cancel` |
| `rejected` | the store is or was switched off |
| `aborted` | the store lost the download or stopped; try again |
| `timeout` | no answer in time, which is also how a network that swallows packets looks, or a download that stood still for 5 minutes |
| `busy` | too many at once; try again |

`invalid`, `incompatible`, `signature`, `downgrade`, `conflict`, `blocked`, `unsupported`, `failed` and `internal` mean what they do for [packages](#checks-and-install). A client must take a code it doesn't know for `internal`.

### In order

1. `services.configure {store:true}` after the owner agreed, then `store.auth.select {mode:"anonymous"}`.
2. `store.search`, then `store.details` with the one package for its page.
3. Subscribe to `store.*`, then `store.install` with `versionCode`, `users` and the page's `certSha256` as `expectedSigners`.
4. Follow `store.progress` until `store.installed` or `store.failed`.
5. `store.updates` once a day, `store.install` without `users` for each the owner wants.

## Google accounts

`accounts.google.*` manage the main user's Google accounts in Android's account manager; microG holds them. All three answer `rejected` while microG is off.

`accounts.google.add` opens microG's own sign-in screen on a display (a `display.create` one or 0); the owner signs in there, and the password never passes through this protocol. The call returns once the screen is started, not when the account exists: list the accounts again afterwards. It is `rejected` while the push mode is `off`, because microG can't register the phone then. `accounts.google.remove` compares the address without case (`not_found` if there is none). Addresses appear only in these replies, never in events or the log.

## Clipboard

The primary clip, read and written by the system app with no app in the foreground (it holds `READ_CLIPBOARD_IN_BACKGROUND` through the platform signature and is the default input method, the two ways Android lets an app read the clipboard in the background).

`Clip`: `{empty, mimeTypes?, label?, sensitive?, text?, html?, uri?, truncated?, items?, source?:"device"|"set"}`. `text` and `html` are the first item's, cut at 131072 characters (`truncated`); `items` counts the items when there are several; `sensitive` is Android's `EXTRA_IS_SENSITIVE` (passwords from a password manager). `source` is `set` for the clip `clipboard.set` wrote in the last 5 s, `device` otherwise. Clip contents come from apps and are untrusted.

`clipboard.changed` fires on every change of the primary clip, the portal's own included (`source:"set"`); an identical clip within 5 s is reported once.

## Screen streams

Any display, the main screen (0) included, can be streamed as H.264 from inside the device, without adb or scrcpy: the system app mirrors the display into a virtual display that feeds a MediaCodec encoder (`CAPTURE_VIDEO_OUTPUT`, `CAPTURE_SECURE_VIDEO_OUTPUT`) and writes what it encodes to the socket. Each connection is one stream with its own encoder, so clients of one display can ask for different sizes and rates.

### Socket: `@popcan.screen`

Same peer rule as `@popcan.device` (root, shell, system). The client sends one JSON line:

```json
{"display":0,"maxSize":1280,"bitRate":4000000,"maxFps":30}
```

| Field | Default | |
|---|---|---|
| `display` | 0 | a display id from `display.list` |
| `maxSize` | 0 | the longest side in pixels (0 to 4096); 0 keeps the display's size |
| `bitRate` | 8000000 | bits per second, 100000 to 100000000 |
| `maxFps` | 30 | 1 to 120; frames come only when the display changes (see below), and never faster than the compositor's 30 a second. A lower `maxFps` encodes and sends fewer frames; it doesn't make apps render fewer (DECISIONS 113), except the browser, which draws at the rate of the fastest open stream, between 5 and 15 a second (DECISIONS 166) |
| `iFrameInterval` | 10 | seconds between keyframes, 1 to 3600 |
| `codec` | `h264` | the only codec |
| `framing` | | `length` puts the length before every frame (feature `screenFrames`) |

The device answers with one JSON line, `{"ok":false,"error":{code,message}}` and closes (`bad_params`, `not_found` for an unknown display, `busy` beyond 8 streams, `rejected` when the display can't be mirrored), or

```json
{"ok":true,"width":1280,"height":576,"codec":"h264","format":"annexb","display":0}
```

followed by raw H.264 in Annex B byte-stream form (start codes, no length prefixes, no other framing): SPS and PPS first, then a keyframe, then frames as the encoder produces them. Width and height are multiples of 8 within the encoder's limits (the software encoder may scale a large display down further): of the sizes within 5% of the largest, the one closest to the display's aspect ratio, so the picture has no black edges (1080 × 2400 streams as 904 × 2008). The profile is Constrained Baseline.

With `"framing":"length"` the answer carries `"framing":"length"` too, and the same bytes come in pieces: a big-endian uint32 length, then that many bytes of Annex B. A piece is what the encoder gives out at once: SPS and PPS together, or one whole frame. So a client knows that a frame has ended when it ends, and need not wait for the next one or for silence.

Frames follow what the display draws. The encoder is not asked to repeat the last frame (Android's software encoder ignored that request anyway), so a still screen sends almost nothing (0.1 to 0.2 frames a second measured on a still web page) and the last frame stays valid; a virtual display nothing has drawn on yet sends no bytes at all after the JSON line, not even SPS and PPS, until something appears on it. A client must not treat silence as a stalled stream.

When the display changes size (the main screen rotates, a display is resized), the device restarts the encoder and the stream goes on with a new SPS, PPS and keyframe of the new size; no JSON line is sent again, so clients take sizes from the SPS (WebCodecs and ffmpeg do). When the display is removed the stream ends.

While streaming, the client may send JSON lines on the same connection: `{"keyframe":true}` makes the encoder emit a keyframe next (after a decoder reset or a dropped frame). The keyframe comes with the next frame the display draws. When the display draws nothing for 0.4 s, the device restarts the stream's encoder instead, and the stream goes on with SPS, PPS and a keyframe of the unchanged picture, as after a size change, usually within a second of the request; it does so at most once a second per stream, whatever the client asks. A display nothing has drawn on still sends nothing. `{"bitRate":n}` (feature `screenFrames`) changes the bit rate from the next frames on, without a keyframe and also for later restarts of the encoder; a value outside the range of `bitRate` above is ignored, and `display.streams` shows the rate in force. `display.keyframe {display}` on the control socket does the same for every stream of the display. Closing the connection stops the stream and its encoder.

The mirror is a virtual display Android has while the stream runs (named `popcan-screen`). It has no windows, so the device keeps it out of `display.list` and answers `not_found` for it to streams, input, screenshots, `display.launch` and `browser.open` (DECISIONS 82). Protected (`FLAG_SECURE`) windows show in streams as in screenshots (feature `protectedWindows`, DECISIONS 187; an image without it gives black). The flag stays as the app set it, and every other app that records the screen or takes a picture of it still gets black. The encoder is software (Codec2's `c2.android.avc.encoder`); a 1080 × 2400 display at 60 fps used about one CPU core, so lower `maxSize` and `maxFps` for many streams. The compositor draws at most 30 frames a second, whatever `androidboot.redroid_fps` asks for (DECISIONS 108).

## Shared storage

The user's shared storage (`/sdcard`, the files apps see in Downloads, DCIM, Pictures and so on) is reached through the system app, which writes through Android's media storage like an app with all-files access does, so the media index sees new files at once. Paths are relative to the storage root: `/` is `/sdcard`, `/Download/a.pdf` a file in it. `..` is refused, links never lead outside the root, and `Android/data` and `Android/obb` (apps' own external storage) are refused (`rejected`): those go through [App data](#app-data), which audits them.

`type` is `file`, `dir`, `link` or `other`; `size` is in bytes (0 for directories); `mtime` is ms since the epoch. Errors: `not_found`, `conflict` (the target exists, isn't empty or is a file where a directory was asked for), `rejected`, `storage`, `bad_params`.

### Socket: `@popcan.files`

File contents go over their own socket, one transfer per connection, with the peer rule of `@popcan.device`. The client sends a header line:

- `{"op":"read","path":"/DCIM/a.jpg","offset"?:0,"size"?:…}`: the device answers `{"ok":true,"size":n,"total":t,"offset":o}` and sends exactly `n` bytes (the rest of the file from `offset`, or at most `size`), then closes.
- `{"op":"write","path":"/Download/a.bin","size":n,"offset"?:o,"mkdirs"?:true}`: the device answers `{"ok":true}`, reads exactly `n` bytes, syncs and answers `{"ok":true,"path","size","total","sha256"}` (the SHA-256 of the bytes this call wrote), then closes. Without `offset` the file is created or truncated first; with `offset` (at most the file's current length) the bytes are written there and the rest is kept, so an interrupted upload resumes. Missing parent directories are created unless `mkdirs` is false. `storage` when the size plus 512 MiB would not fit.
- The same with `"expect":{"size":n,"mtime":ms}` (feature `fileExpect`) replaces a file only while it is the one the client has read: both values are those of `files.stat` from before the read. The device compares them before it answers `{"ok":true}`, takes the bytes into memory, compares again and only then writes, so neither a slow client nor a connection that breaks leaves half a file. When the file has changed or is gone, the answer is `conflict` and nothing was written. At most 16 MiB, no `offset`, and no directory is created. An app that writes between the second comparison and the write, a moment of microseconds, is still overwritten: Android has no lock that apps respect.

A refusal is `{"ok":false,"error":{code,message}}` before any byte, or after the last one when the write itself failed. At most 4 transfers run at once; a connection silent for 60 s is closed.

**Clone profiles** (feature `fileUsers`). `user` in every `files.*` call and in the header of a transfer names whose shared storage is meant, the main user's (0) by default. A profile that does not run has no storage: `not_found`.

### Saved files

With feature `filesSaved` the device says which files apps leave on the shared storage. `SavedFile`:

```json
{"id":42,"user":10,"package":"com.example.app","kind":"print","path":"/Download/Invoice.pdf","type":"application/pdf","size":48211,"time":1767093600000}
```

- `id` grows with every file and is never given twice by one phone. `user` is left out for the main user. `path` is relative to that user's storage, as in `files.*`. `time` is when the device found the file whole, in ms since the epoch.
- `kind` is `print` (a print of an app became a PDF), `download` (Android's downloads and those of Chromium) or `saved` (anything else an app put there, through Android's media store or by a path).
- `package` is the app that printed, asked for the download or created the file; it is missing when Android does not know. `own:true` marks a file written over `@popcan.files`; such a file has no `package`.
- A file is announced once, when it is whole: published in the media store, or closed by the app that wrote it. Empty files, hidden files and names of unfinished downloads (`.part`, `.tmp`, `.crdownload` and the like) are left out until they get their final name. Moving or renaming a file that was announced says nothing. A file written anew is announced again, at most once a minute.
- `files.saved` collects what comes within a second, at most 50 files; `more:true` says that there are others, which `files.recent {after:<id of the last one>}` gives. `last` is the newest id of the phone.
- The device keeps the last 2000 for 30 days, over restarts too; fewer when their paths are very long. After a break a client asks `files.recent` with the last id it has seen. A `last` below that id means that the phone's data was reset: start again from 0.

Names, paths and types come from apps and web pages and are untrusted display text.

### Printing

With feature `print` an app that prints gets a PDF in `Download` of its own user at once, without a dialog. The name comes from the print job, with a number added when it is taken. The paper is the one the app asks for, otherwise A4, or Letter where the phone's region uses it. The app sees its job completed, failed or cancelled as with a printer, and the file is announced with `kind:"print"`. A job fails when the app lays nothing out or writes nothing for 2 minutes, writes for longer than 15 minutes or more than 512 MiB, writes something that is no PDF, or has printed 60 documents within ten minutes; then nothing stays in `Download`.

One job of an app runs at a time and eight more wait; further ones fail. The next one begins once the app has answered the one before, also when that was cancelled or took too long, or has let go of what it writes to. An app whose writing breaks one of the limits is told to cancel; one that goes on writing finds its pipe closed after another 15 minutes or 512 MiB. An app that gives no answer within 2 minutes after such an end gets its waiting jobs and new ones back as failed until its process ends. Other apps don't wait for it.

A page in a browser can print by itself. A job of a browser (any app that opens every web address) therefore fails, without a word on the screen, unless somebody did something on its display within the 60 seconds before: a call of `input.*`, `ime.commit`, `ime.compose`, `ime.delete`, `ime.key`, `ime.action`, `ui.act`, `ui.global`, `ui.scrollTo`, `display.launch`, `apps.launch`, `browser.open`, `web.navigate`, `notifications.open` or `notifications.action`, by a person or an agent. Each pays for one job, and at most four wait on a display. A finger or a key counts when it goes down, not when a later call moves or lifts it, and a call that ends in `bad_params`, `not_found`, `no_editor` or `excluded` doesn't count. The display is the one where the call acts: that of the element, of the page, of the app that has the keyboard (each one that shows this app, when `ime.*` names none), and for a notification the main one and those that show its app. A browser gets 20 documents of one name within ten minutes.

## Logs

Android's log (logcat's `main`, `system` and `crash` buffers by default; `radio` and `kernel` on request) is read through the root helper `popcan-data`, which runs `logcat` as the `log` user. `LogEntry`:

```json
{"time":1733389203512,"pid":4211,"tid":4230,"uid":10112,"level":"I","tag":"chromium","message":"…","buffer":"main"}
```

`level` is `V`, `D`, `I`, `W`, `E` or `F`; `time` is ms since the epoch. `message` and `tag` come from apps and are untrusted display text.

Filters: `package` (its uid, so every process of the app), `uid`, `pid`, `since` (ms since the epoch), `level` (the lowest level kept), `tag` or `tags` (exact tags, up to 32), `buffers` (`main`, `radio`, `system`, `crash`, `kernel`). `logs.read` returns the newest `max` matching entries (at most 5000 and about 4 MiB; `truncated` when more matched).

### Socket: `@popcan.logs`

Following the log is a stream: the client sends the same filters as one JSON line, plus `tail` (start with that many recent entries) or `since` (start there; otherwise from now). The device answers `{"ok":true}` and then one `LogEntry` per line as they are written, until the client closes. At most 4 followers.

## App data

An app's private data can be listed, queried and copied out or replaced without adb. The system app can't read other apps' files, so the root helper `popcan-data` ([cmd/popcan-data](../cmd/popcan-data/README.md)) does it, in a child process running as the app's own uid, never as root. Every operation is reported with `appdata.audit`, successful or not. The system app's own data is refused (`rejected`).

`appdata.databases` lists SQLite files (by their header) in the app's data and device-protected data, six levels deep, at most 200: `path` is `data/<path>` or `user_de/<path>`, `wal` tells whether a `-wal` file is next to it.

`appdata.query` runs `sql` on one of them with `sqlite3` as the app: `db` is a `path` from `appdata.databases` or a bare file name in `data/databases/`. The database is opened read-only with `PRAGMA query_only`, in sqlite3's safe mode (no `ATTACH`, no file functions, no extensions), and no dot commands: a write fails with `rejected`, and the app's file is never modified. Readers don't block a WAL database's writer; a database in rollback-journal mode is locked against writes for as long as the query runs (at most `timeoutMs`, 30 s), and a query waits up to 2 s for the app's own lock. `rows` are arrays in `columns` order (the columns of the first row); several statements append their rows. BLOBs come out as raw text, so select `hex(col)` instead. `truncated` when `maxRows` (at most 10000) or `maxBytes` (at most 8 MiB) cut it. A WAL database whose `-shm` file is missing (the app closed it cleanly) can't be opened read-only, and one the app holds with an exclusive lock (Chromium does while it runs) can't be read at all; both are then read with `immutable=1` and `immutable:true` in the reply, which reads the main file as it is: complete unless a `-wal` file holds unmerged changes, and possibly mid-write while the app runs (stop it with `apps.stop` for a consistent read). Errors: `not_found`, `rejected` (sqlite3's message), `timeout`.

`appdata.list`, `appdata.stat`, `appdata.mkdir`, `appdata.move` and `appdata.delete` inspect and modify files inside one app part (`data`, `user_de`, `external`, `obb`; default `data`) directly as the app's own uid, without stopping the app. Paths are relative to that part's root; `..` and symlinks are refused (`bad_params` / `rejected`). Modifying an open database, WAL journal or cached preference file while the app runs does not flush the app's in-memory state (`apps.stop` for quiesced edits, `apps.freeze` / backup for consistent snapshots).

### Socket: `@popcan.appdata`

Backups, clones and live file transfers run over their own socket (the peer rule of `@popcan.device`, at most 2 at once). The client sends a header line:

- `{"op":"export","package":"com.example.app","user"?:0,"parts"?:["data","user_de","keystore"],"cache"?:false}`: the app is force-stopped first, then the device answers `{"ok":true}` and sends a tar (POSIX/PAX) until it closes. A stream that ends without tar's end-of-archive blocks failed.
- `{"op":"import","package":"com.example.app","user"?:0,"size":n,"parts"?:["data","user_de","keystore"]}`: the app is force-stopped first and again after restore; the device answers `{"ok":true}`, reads exactly `n` bytes of tar, and answers `{"ok":true,"entries","bytes","skipped"}` or an error, then closes.
- `{"op":"read","package":"com.example.app","user"?:0,"part"?:"data","path":"/files/a.bin","offset"?:0,"size"?:…}`: without stopping the app, the device answers `{"ok":true,"part","path","size","total","offset"}` and sends `size` bytes, then closes.
- `{"op":"write","package":"com.example.app","user"?:0,"part"?:"data","path":"/files/a.bin","size":n,"offset"?:o,"mkdirs"?:true}`: without stopping the app, the device answers `{"ok":true}`, reads `n` bytes, syncs and answers `{"ok":true,"part","path","size","total","sha256"}`, then closes. Without `offset` the file is created or truncated first; with `offset` (at most current length) bytes overwrite/resume in place.

`read` and `write` take regular files only: a link, a named pipe, a socket or a device in the app's directories is `rejected` at once, without waiting for its other end.

| Part | Directory | In the archive |
|---|---|---|
| `data` | `/data/user/<user>/<package>` (credential-protected data) | `data/…` |
| `user_de` | `/data/user_de/<user>/<package>` (device-protected data) | `user_de/…` |
| `external` | `/sdcard/Android/data/<package>` | `external/…` |
| `obb` | `/sdcard/Android/obb/<package>` | `obb/…` |
| `keystore` | Android Keystore2 client keys (`domain=0`, `key_type=0`) for the app's UID | `keystore/keys.json` |

`parts` defaults to `data`, `user_de` and `keystore`. Export skips the contents of `cache/` and `code_cache/` unless `cache`, keeps symlinks as symlinks, and records modes, times, numeric owners and, where the kernel has them, SELinux labels. Import first empties every part it restores, then extracts: entries outside those parts, with `..` or absolute names, or under a symlink are refused (`invalid`, nothing outside the app's directories is touched), hard links and device files are skipped. Files belong to the app's uid (on another device, or after a reinstall, the new one), cache directories to its cache group; modes and times come from the archive. `keystore/keys.json` exports and restores software KeyMaster-wrapped AndroidKeyStore keys mapped to the target package/user UID, allowing backups and clones across profiles and servers running software KeyMaster. On a kernel with SELinux the parts are relabelled with `restorecon`. External parts' directories are created for the app if missing (user 0 only). Restoring a backup of another version of the app is the caller's choice; Android doesn't check it.

## App control

`apps.launch` starts an app's launcher activity (or `activity`) on a display, the main screen by default, exactly as `display.launch`. `apps.stop` force-stops it. `apps.freeze` freezes or thaws an app's processes through their `cgroup.freeze` so idle background agents hold zero CPU without closing the task. Android doesn't know they are frozen (its own freezer can't run in a container, DECISIONS 107): a synchronous binder call into a frozen app blocks its caller until the app is thawed, and a broadcast to it, a push included, is not deferred and may time out into an ANR that kills the app (DECISIONS 110). Thaw an app before anything is expected to reach it. `apps.clearData` wipes its data and `apps.clearCache` only its caches, as Settings would; both act on installed apps and refuse the system app. `apps.list` items carry `running` when a process of that user's copy runs; `apps.running` lists processes with their packages and `importance` (Android's `RunningAppProcessInfo` values: 100 foreground, 125 foreground service, 200 visible, 300 service, 400 cached), with `user` for a profile's process and `frozen:true` (feature `appFrozen`) while the process's freezer cgroup holds it frozen, which in practice means `apps.freeze` froze it, since Android's cached-app freezer never runs in a container; a process frozen with `apps.freeze` thaws only with `frozen:false`. `profiles.*` creates and manages Android `PROFILE_CLONE` users (`user > 0`) sharing the primary user's APK binary while keeping app storage, clipboard, and per-UID location overrides isolated per user ID. Installing, updating (an install over the installed app) and uninstalling are [Packages](#packages).

### Closing an app

With feature `appClose`, `apps.close` does what a swipe in the recent apps does: it removes every task of that user's copy of the app, on all displays, and then ends its processes that do nothing Android counts as work. Unlike `apps.stop` it does not put the app into Android's stopped state, so pushes, alarms and jobs still start it. A task counts when its first activity is the app's; a screen of the app inside another app's task stays. An app frozen with `apps.freeze` is thawed first.

The answer comes once the tasks and processes are gone, after 2 s at most. An app that is just starting gets up to 2 s more to come up first: Android goes on waiting for a process that ends before it reported, and then takes down the task of whoever opened the app again meanwhile.

The fields:

- `closed`: no task is left. `tasks` is how many were removed, 0 when the app had none.
- `running`: a process is still there, because Android needs it (a service another app uses, for example) or something started it again. `closed:true, running:true` is a success.
- `kept`: why the app was left alone. Then `closed` is false, `tasks` is 0 and no task was touched: a frozen app is still frozen, unless the reason only came up while it was being thawed, since the phone looks again right before it removes the tasks. The first that applies:

| `kept` | When |
|---|---|
| `front` | the app is on top or visible on a display in `watched`, also as a screen in another app's task. The phone can't know who looks at a display, so without `watched` nothing is kept for this |
| `call` | it shows a notification of the category `call`, or the phone is in a call and the app plays, records or is the default dialer |
| `playing` | it plays sound, or its media session says that it plays. Short effects of a `SoundPool` don't count, since Android never learns that they ended |
| `service` | it has a foreground service: a download, navigation, a recording |
| `home` | it is the home screen |
| `keyboard` | it is an enabled keyboard |

What keeps one user's copy does not keep another's. Muted video without a media session isn't recognised, and an app whose foreground service never ends always stays. `playing` and `service` of a frozen app can't change until it is thawed.

Errors: `bad_params`; `not_found` for an app or a user that isn't there; `rejected` for the system app, packages with a system uid and the main user's Chromium, whose windows `browser.close` closes; `not_ready` while the notification listener isn't connected. If one of the checks fails, nothing is closed.
### Starts of apps

Feature `appEnded`. The system app follows every start made with `display.launch`, `apps.launch` or its recents screen for up to 15 seconds, without holding up the answer of the call. Starts from a notification, a link on the phone or another app are not followed, nor is Chromium's own window.

- `apps.started`: the process of the app's window has run for one second. The app is still followed, so an `apps.ended` can come after it.
- `apps.ended`: Android recorded the end of a process of the app after the start, and for three seconds the process its window belongs to was not running. An app that starts itself again gives no such event, nor does one that only opened another app.

`kind` comes from Android's exit record alone:

| `kind` | Android says |
|---|---|
| `crash` | a crash of Java or native code |
| `missing` | a crash by `UnsatisfiedLinkError`, `NoClassDefFoundError`, `ClassNotFoundException` or `Resources$NotFoundException` |
| `memory` | killed for lack of memory, or a crash by `OutOfMemoryError` |
| `silent` | it did not answer |
| `quit` | it ended its own process; `status` is the exit code |
| `ended` | a signal (`status`) ended it, or it could not be initialised; who sent the signal is not known |

An app stopped by the owner, by Popcan, for an update or for a changed permission gives no event, also when another process of it failed before. Neither does one that ends without an error (`quit`, `ended`) after somebody did something on its display while it ran, or after it opened another app, also one that was there before the start. An app that only goes back to what was there before is told. A start that is followed by another one of the same app gives no event of its own.

`error` is the class of the exception, at most 200 characters, from the log of the crash; its message may hold personal data and is never sent. `own:true` states one fact: that class is neither Android's nor Kotlin's or AndroidX's. An app that refuses a phone usually ends this way, but Android does not say why an app ended, so neither does this protocol. `error` and `own` come from the app and are untrusted.

`cleared:true`: the window Android kept of the dead app (its splash screen, when the next activity belongs to a process that never started) was still in front on its display, and the device removed that task. The app's data stays.

### Profiles

With feature `appUsers` the calls an app's page needs take `user` (0, the main user, by default) and act on that user's copy only: `apps.list`, `apps.icon`, `apps.colors`, `apps.permissions`, `apps.permissions.set`, `apps.access`, `apps.access.set`, `apps.sizes`, `apps.enabled.set`, `packages.export` and the export header, besides `apps.launch`, `apps.stop`, `apps.clearData`, `apps.clearCache`, `apps.freeze` and `apps.running`, which took it before, and `apps.close`. Their replies carry `user` when it isn't 0, so a client that sends none sees no change. A `user` that isn't a clone profile is `not_found`, and so is an app the user doesn't have, whoever else has it: an app that only a profile has is found with that `user`, and is `not_found` without it. `packages.list {allUsers:true}` names the `users` of each app and those of them that disabled it (`disabledUsers`); `enabled` is the main user's.

A profile's copy has its own permissions, its own special accesses, its own data, cache and enabled state; its code, versions, signers, icon and colours are the main user's APK's. Settings act on a stopped profile without starting it. Two things Android keeps for the app as a whole: whether it may open web links (`openLinks`, `links`) is per user, but `domains`, `verifiedDomains` and `takenDomains` are the package's; and the power allowlist (`battery:"unrestricted"`) is per package, for every user at once, so in a profile `battery` can only switch between `optimized` and `restricted` and a change to or from `unrestricted` is `rejected` there; set it on the main user's copy. `display.launch` with `uri` and `user` resolves among that user's apps only: a link nothing in the profile handles is `not_found` rather than opening the main user's app across the profile boundary, except that an `http` or `https` VIEW without `package` opens the display's Chromium window, which belongs to the main user.

## App colours

`apps.colors` (feature `appColors`) reads the colours an app declares for itself, so a client can draw its cards in the app's look. The theme is the launcher activity's (else the application's), applied to a fresh theme of the app's own resources; nothing of the app runs. `primary` is the theme's `colorPrimary` (the app's own attribute, as AppCompat and Material Components declare it, else `android:colorPrimary`), `accent` its `colorAccent` (else `android:colorAccent`, else Material's `colorSecondary`). A value counts only when a style of the app itself set it: values from the platform's themes and from the AppCompat, Material Components and Material 3 library themes (`Base.*`, `Platform.*`, `ThemeOverlay.*`, `Theme.AppCompat*`, `Theme.MaterialComponents*`, `Theme.Material3*`, `Theme.Design*`) are left out, so a library's default purple never passes as the app's brand. `background` is the background layer of an adaptive launcher icon when it is a plain colour. Colours less than half opaque are left out, the alpha of the others dropped. Each field is absent when the app doesn't declare it. Errors: `not_found`.

## App settings

What Settings' app info screen shows and changes, for the main user or, with `user` and feature `appUsers`, a clone profile's copy ([Profiles](#profiles)). Every call that changes an app refuses the system app itself (`rejected`) and acts on installed apps only (`not_found`).

### Permissions

`AppPermissions` (feature `appPermissions`):

```json
{"package":"com.example.app","permissions":[{"group":"camera","level":"use","levels":["use","ask","deny"],"origin":"popcan"},
 {"group":"location","level":"ask","levels":["allow","use","ask","deny"]},{"group":"contacts","level":"deny","levels":["allow","ask","deny"],"fixed":true,"origin":"owner"}],
 "notRequested":["phone","sms","calendar","mic","files","notifications","nearby","activity","sensors"]}
```

A group is in `permissions` when the app requests at least one of its runtime (dangerous) permissions, otherwise in `notRequested`, in this order:

| Group | Android permissions |
|---|---|
| `contacts` | `READ_CONTACTS`, `WRITE_CONTACTS`, `GET_ACCOUNTS` |
| `phone` | `READ_PHONE_STATE`, `READ_PHONE_NUMBERS`, `CALL_PHONE`, `ANSWER_PHONE_CALLS`, `ADD_VOICEMAIL`, `USE_SIP`, `ACCEPT_HANDOVER`, `READ_CALL_LOG`, `WRITE_CALL_LOG`, `PROCESS_OUTGOING_CALLS` |
| `sms` | `SEND_SMS`, `RECEIVE_SMS`, `READ_SMS`, `RECEIVE_WAP_PUSH`, `RECEIVE_MMS`, `READ_CELL_BROADCASTS` |
| `calendar` | `READ_CALENDAR`, `WRITE_CALENDAR` |
| `camera` | `CAMERA` |
| `mic` | `RECORD_AUDIO` |
| `location` | `ACCESS_FINE_LOCATION`, `ACCESS_COARSE_LOCATION`; `ACCESS_BACKGROUND_LOCATION` for `allow` |
| `files` | `READ_EXTERNAL_STORAGE`, `WRITE_EXTERNAL_STORAGE`, `READ_MEDIA_IMAGES`, `READ_MEDIA_VIDEO`, `READ_MEDIA_AUDIO`, `READ_MEDIA_VISUAL_USER_SELECTED`, `ACCESS_MEDIA_LOCATION` |
| `notifications` | `POST_NOTIFICATIONS` |
| `nearby` | `BLUETOOTH_SCAN`, `BLUETOOTH_CONNECT`, `BLUETOOTH_ADVERTISE`, `NEARBY_WIFI_DEVICES`, `UWB_RANGING`, `RANGING` |
| `activity` | `ACTIVITY_RECOGNITION` (feature `permissionPolicy`) |
| `sensors` | `BODY_SENSORS`, `health.READ_HEART_RATE`, `BODY_SENSORS_BACKGROUND`, `health.READ_HEALTH_DATA_IN_BACKGROUND` (feature `permissionPolicy`) |

Call log permissions count as `phone`. Only permissions whose protection is `dangerous` (without the `development` or `appop` flag) count. A group counts as granted when any of its foreground permissions is granted. `level`:

- `allow`: granted; for `location` also in the background.
- `use`: granted while the app is in use: `camera` and `mic` when granted, `location` without background access.
- `ask`: not granted and not denied for good, or granted only once (a one-time grant).
- `deny`: not granted and fixed by the user (Settings' "Don't allow"; the app can't ask again).

`levels` lists what the group can be set to: `use`, `ask`, `deny` for `camera` and `mic`; for `location` also `allow` when the app requests background location; `allow`, `ask`, `deny` for the rest. `fixed` marks a group that a device policy or the system holds; it can't be changed. `origin` (feature `permissionPolicy`) tells who decided: `owner` when the owner chose a level with `apps.permissions.set`, `popcan` when the [permission policy](#permission-policy) granted it, `app` when it is granted some other way (a dialog in the app, Android's own settings); absent for a group nobody granted. `refused` (feature `permissionPolicy`) marks a group where Android refused a grant the policy tried, or an owner's choice the device couldn't apply, for the installed version of the app.

`apps.permissions.set` sets one group as Settings does: `allow` and `use` grant the group's requested permissions (background location only for `allow`), allowlisting restricted ones; permissions Android won't grant to this app (storage permissions for apps targeting Android 13 or later) are skipped. `ask` revokes them and, for `camera`, `mic` and `location`, asks every time (one-time grants). `deny` revokes them and fixes the denial. Revoking a granted permission kills the app's processes, as Android always does. With feature `permissionPolicy` the level is also remembered as the owner's choice for that app and group: it is applied again after an update or a reinstall, and the policy never grants that group by itself. `level:"default"` drops the choice, clears the user flags Android keeps on the group's permissions and lets the policy grant the group again. Errors: `bad_params` (unknown group or level, or a level not in `levels`), `not_found` (the app isn't installed for the user or doesn't request the group; `apps.permissions` of an app that isn't installed answered `internal` before `appUsers`), `rejected` (a `fixed` group, or the group didn't reach the level).

### Enabled

`apps.enabled.set {enabled:false}` disables the app for the user (`COMPONENT_ENABLED_STATE_DISABLED_USER`): it stops, leaves `apps.list` and can't be started, but stays installed with its data and stays in `packages.list` with `enabled:false`. `enabled:true` gives it back its default state, as Settings' "Enable" (or enables it outright when its manifest disables it). Disabling is refused (`rejected`) for the system app, `android`, SystemUI, the permission controller, the package installer, the WebView provider, Chromium, the network stack, telecom, the fused location provider, `com.android.providers.*`, persistent apps and apps with a system uid (below 10000, such as Settings and Phone); enabling never is (feature `appEnabled`).

### Sizes

`apps.sizes` (feature `appSizes`) reads `StorageStatsManager` for the user on internal storage: `app` is the code (APKs, native libraries, compiled code; for an app on the system image only an update installed over it counts), `data` the app's data without caches, `cache` its cache directories. Packages that aren't installed are left out; without `packages` (at most 500) it lists every installed package, at most 1000, sorted by package name. Android may compute sizes by walking the files, so a long list takes seconds.

### Access

`AppAccess` (feature `appAccess`):

```json
{"package":"com.example.app","battery":"optimized","backgroundData":true,"overlay":false,"installUnknown":false,
 "openLinks":true,"verifiedDomains":["example.com"],"overlayRequested":true,"installUnknownRequested":false,
 "exactAlarm":true,"exactAlarmRequested":true,"hibernation":false,"fullScreen":false,"fullScreenRequested":true,"allFiles":false,"allFilesRequested":false,
 "links":false,"domains":["example.com","www.example.com"],"selectedDomains":[],"takenDomains":[]}
```

- `battery`: `unrestricted` when the app is on the power allowlist (Doze and App Standby don't hold it back, `dumpsys deviceidle whitelist`), `restricted` when the `RUN_ANY_IN_BACKGROUND` app op is ignored (no background work), `optimized` otherwise.
- `backgroundData`: false when the app's uid policy rejects metered background data (Settings' "Background data", `POLICY_REJECT_METERED_BACKGROUND`); only metered networks are affected, and the simulated Wi-Fi is not metered.
- `overlay`: the `SYSTEM_ALERT_WINDOW` app op ("Display over other apps"); `installUnknown`: the `REQUEST_INSTALL_PACKAGES` app op ("Install unknown apps"). `overlayRequested` and `installUnknownRequested` tell whether the app requests those permissions at all.
- `openLinks`: whether the app may open the web links it declares (Settings' "Open supported links"); `verifiedDomains`: the hosts Android verified for it (App Links), sorted.
- With feature `permissionPolicy`: `exactAlarm`, whether the app may schedule exact alarms (the `SCHEDULE_EXACT_ALARM` app op, or `USE_EXACT_ALARM`; Android 14 denies it by default to apps targeting 13 or later); `hibernation`, whether Android may take the app's permissions away and hibernate it when unused (false when the `AUTO_REVOKE_PERMISSIONS_IF_UNUSED` app op is ignored); `fullScreen`, the `USE_FULL_SCREEN_INTENT` app op; `allFiles`, the `MANAGE_EXTERNAL_STORAGE` app op ("All files access"). `exactAlarmRequested`, `fullScreenRequested` and `allFilesRequested` tell whether the app requests those permissions.
- With feature `linkSelection`: `domains`, every web host the app declares in an `http`/`https` intent filter, sorted; `selectedDomains`, the ones selected for it in Settings' "Supported web addresses" (`DOMAIN_STATE_SELECTED`, for the user); `takenDomains`, the ones another app verified, which no selection can give this app (`getOwnersForDomain`); `links`, true when `openLinks` is on and each of `domains` is verified, selected or taken, so every link the app can get opens in it (false for an app that declares none).

`apps.access.set` changes the fields it is given: `battery` `unrestricted` puts the app on the power allowlist and allows background work, `optimized` takes it off and allows background work, `restricted` takes it off and stops background work; `overlay` and `installUnknown` set their app op to allowed or errored, as Settings does, and are refused (`rejected`) for an app that doesn't request the permission; `exactAlarm`, `fullScreen` and `allFiles` work the same way, and `hibernation:false` ignores the app op (`true` allows it). An app the system keeps on its own power allowlist can't leave `unrestricted` (`rejected`, the other fields are applied). `links:true` turns `openLinks` on and selects each declared host that isn't verified, as Settings' "Supported web addresses" does (`setDomainVerificationUserSelection` for the user, which takes the host from another app that had selected it); it is refused (`rejected`) for an app that declares no web hosts, and a host another app verified is left out (it is in `takenDomains`; a host that another app verifies while the call runs ends it `rejected` after the rest is applied). `links:false` clears the app's selected hosts and leaves `openLinks` as it is. Android keeps selections over updates for the hosts the new version still declares; they are not part of the permission policy.

### Permission policy

With feature `permissionPolicy` the system app grants apps their permissions by itself, whoever installed them: Popcan's installer, or another installer on the device (an app store). The policy is stored on the device, so it works without the server.

```json
{"version":"3f2a","mode":"all","special":["exactAlarm","noHibernation","battery"],"exclude":["sms"],
 "apps":{"com.example.app":{"camera":"deny"}},"access":{"com.example.app":{"exactAlarm":false,"battery":"restricted"}}}
```

- `version`: any string up to 256 characters the server picks, returned as stored, so it can tell whether the device has its current policy (empty until the first `permissions.policy.set`).
- `mode`: `all` grants by default, `off` grants nothing by itself (installs with `grant` grant nothing either); the owner's choices still apply. `permissions.policy.get` answers `none` until the first `permissions.policy.set` (it is refused in a set): see below.
- `special`: which special accesses `all` grants: `exactAlarm` (the exact alarm app op, for apps that request `SCHEDULE_EXACT_ALARM`), `noHibernation` (Android never takes the app's permissions away for being unused), `battery` (the power allowlist, for apps that request `REQUEST_IGNORE_BATTERY_OPTIMIZATIONS` and hold `POST_NOTIFICATIONS`). Absent means all three.
- `exclude`: groups never granted by default.
- `apps`: the owner's choices, package to group to level; `apps.permissions.set` adds to it. A `permissions.policy.set` without `apps` (or with `null`) keeps the stored choices; with `apps`, the choices are replaced (`{}` drops them all), and a dropped choice is handled as `level:"default"`. A `null` `special` or `exclude` counts as omitted.
- `access`: the owner's special-access choices, package to `exactAlarm`, `hibernation`, `fullScreen`, `allFiles` (true or false, as in `apps.access.set`) and `battery` (`unrestricted`, `optimized`, `restricted`); `apps.access.set` adds the fields it is given. Kept and replaced like `apps`. A dropped choice leaves the app op as it is.
- `users` (feature `appUsers`): the owner's choices for clone profiles, user (a decimal string, 1 to 999) to `{apps, access}`, each like the main user's `apps` and `access`; `apps.permissions.set` and `apps.access.set` with a `user` add to it. Absent until the first choice for a profile or the first `permissions.policy.set` with `users`, and from then on always there (`{}` with no choices). Kept and replaced like `apps`: without `users` (or with `null`) the stored profiles' choices stay, with it they are replaced as a whole; a user with no choices is left out.
- `lastPass` (only in `permissions.policy.get`): `{version, at, changed}` of the last pass over every app since the system app started: the policy version it used, when it ended (Unix milliseconds), and the packages it changed (those it sent `permissions.reconciled` for). Absent until the first pass ends.

Until the first `permissions.policy.set` the policy is not configured (`mode:"none"`): passes apply only the owner's choices, and installs with `grant` grant the permissions `all` would grant in the session but no special access. So a device whose server turned grants off, or whose owner installed apps with `grant:false`, gets nothing extra before the server pushes its policy. When the system app first starts with this feature (or after its data was wiped) it also holds every installed app that misses a permission `all` would grant, as if installed with `grant:false`; apps that already hold all of theirs are not held. The system app reconciles an app when it is installed or updated (any installer), for every app when it starts and after `permissions.policy.set`, and synchronously right after its own installs, before `packages.installed`. For each app (user apps and user system packages; never the system app):

1. The owner's choices are applied when the group (or the access) isn't at that level. A choice the device can't apply is reported once per app version as `skipped` with reason `rejected` and not tried again until the app is updated or the choice changes.
2. With `mode:"all"`, each requested permission of the groups above that isn't granted is granted (allowlisting restricted ones, background permissions after the foreground ones), unless its group has an owner's choice or is excluded, or Android's flags say the user set or fixed it in Android's own UI (skipped as `user`) or a policy or the system fixed it (`fixed`). Grants the policy made are remembered; their review and one-time flags are cleared.
3. The special accesses above, each only while its app op is at Android's default and the owner has no access choice for it, the power allowlist once per app. Full-screen intents are turned off once per app that requests them (they would cover display 0) unless the owner chose `fullScreen`.

Nothing is ever revoked by the policy itself: only an owner's `ask` or `deny` revokes. Permissions outside the groups above (development, signature and app-op permissions, `SYSTEM_ALERT_WINDOW`, `MANAGE_EXTERNAL_STORAGE`, `REQUEST_INSTALL_PACKAGES`, roles, accessibility, notification listeners, device admin, VPN) are never granted. A grant Android refuses is reported once per app version as `skipped` with reason `rejected` and not retried until the app is updated.

In clone profiles, `mode`, `special` and `exclude` apply as for the main user, except that the power allowlist and turning full-screen intents off are the main user's only. The owner's choices are per user: a choice for a profile never touches the main user's copy or another profile's, and one for the main user never reaches a profile, once `users` is there. Until then (a server without `appUsers` and nothing chosen for a profile yet) the main user's choices keep their old meaning in profiles: the policy doesn't grant those groups to a profile's copy by itself, and nothing else. A profile's choices are applied when it starts, after `permissions.policy.set`, when the app is installed or updated for it, and right after a `store.install` or `packages.install` for it; they are kept over an uninstall and a reinstall, and dropped with the profile: Android gives a new profile the number of a removed one, and it must not inherit its choices. `permissions.reconciled` for a profile carries its `user`, and is sent for profiles only once `users` is there.

Installs with `grant:false` are left alone by steps 2 and 3 until they are installed again with `grant:true`; an install that fails leaves the app held or not as it was. A second pass with nothing to change does nothing and sends no event. `permissions.reconciled` is sent when a pass granted, applied or failed something.

### Keyboard and storage

`ime.suppress {on:true}` (feature `imeSuppress`) keeps the Popcan keyboard's window hidden: a focused editor still binds to it, so `ime.commit`, `ime.key` and the other `ime.*` calls, `input.key` and `ime.start`/`ime.finish` work as usual, while `ime.shown` never comes. Turning it on hides a visible keyboard; after `on:false` the focused editor gets the keyboard at once if it asked for it while it was suppressed, and any editor that asks later shows it as usual. The setting is kept across restarts, and `ime.state` reports it as `suppressed`.

`device.storage` (feature `deviceStorage`) reports the data partition: `dataTotal` is its size, `dataFree` what apps can still use, `dataBytes` the rest (`dataTotal - dataFree`).

## Go client

[`github.com/popcan-app/device/proto`](../proto/README.md) implements this document for Go: `proto.Dial` checks `hello` (protocol `popcan.device`, version 1) and keeps a pool of connections that reconnect with backoff, every method has typed parameters and results on `proto.API`, events fan out by name or `prefix.*`, and the side sockets are `io.Reader`/`io.Writer` helpers. A `Dialer` reaches the sockets: `proto.AbstractDialer` from the device's network namespace, `proto.TCPDialer` through forwarded ports. [`proto/prototest`](../proto/prototest/README.md) is a fake device for tests and [`proto/identity`](../proto/identity/README.md) holds the `POPCAN_*` settings popcan-init accepts. `proto/doc_test.go` reads this document's method, event and socket tables, so a method added here without the package (or the other way round) fails `make check`. `cmd/devicectl` is built on the package.
