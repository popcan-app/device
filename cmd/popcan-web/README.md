# popcan-web

Installed as `/vendor/bin/popcan-web` (root:shell, 0750) and started by init at `post-fs-data` as the `shell` user, with no capabilities. It reads the pages of Chromium and of debuggable WebViews over their DevTools sockets inside Android and turns them into structured content. Only the Popcan system app drives it; the device protocol's `web.*` methods ([docs/PROTOCOL.md](../../docs/PROTOCOL.md#web-content)) are the public face.

## Why shell

Chromium and WebView accept a DevTools connection only from root, `shell` or the app's own uid, so the system app (an app uid) can't connect itself. `shell` is enough for that check and is less than root: the helper needs no capability, no file outside `/proc/net/unix` and `/data/system/packages.list` (group `package_info`), and nothing it does depends on root.

## Socket

Abstract `@popcan.web`, one JSON object per line, the same framing as `@popcan.device` and `@popcan.net`. A connection is accepted only from uid 0 or the uid `/data/system/packages.list` gives `app.popcan.device` (SO_PEERCRED, read again for each connection, `internal/peer`); anything else is closed before a byte is read. At most 8 connections at once; requests on one connection are answered in order.

| Method | Params | Result |
|---|---|---|
| `ping` | | `{}` |
| `targets` | | `{targets:[{page, browser, pid?, id, type, title, url, attached?, visible?, empty?, screen?, windowId?, window?, displayId?, slot?}], unreachable:[browser]}` |
| `snapshot` | `{page, format, maxBytes?, main?, max?}` | as `web.snapshot` |
| `html` | `{page, maxBytes?}` | the serialized DOM (`DOM.getOuterHTML`), as `web.html {clean:false}` |
| `dom`, `forms`, `navigate`, `cookies`, `cookies.clear`, `storage`, `storage.clear` | as the `web.*` method of the same name; with a `site`, `slot` names the profile of Chromium it is read in | |
| `up` | | `{up}`: whether Chromium listens |
| `fetch` | as `web.fetch`, with `slot` for the session and `allowHosts` required | as `web.fetch` |
| `session.sites` | `{slot}` | `{hosts}`: the hosts with a cookie |
| `session.clear` | `{slot, site?, hosts?}` | `{cookies, hosts}`: how many cookies went and for how many hosts the storage was emptied; `hosts` adds hosts without a cookie |
| `session.delete` | `{slot}` | `{deleted}`: Chromium deletes the profile and answers when its cookies and storage are gone (`POST /json/popcan/delete`); `false` when it has none, `in_use` while a window or a request uses it, `unsupported` before browser 1.1 |
| `session.close` | `{slot}` | `{closed}`: the pages it asked to close |
| `dexopt.start`, `dexopt.state`, `dexopt.cancel` | | `{running, startedAt?, endedAt?, result?}`, as `packages.dexopt.*` |
| `downloads.retry` | `{uids:[uid]}` | `{started}`, as `net.downloads.retry` |

The system app adds the display of each page; the helper knows nothing about displays or policy.

## How it reads pages

- Browsers are found in `/proc/net/unix`: listening abstract sockets named `chrome_devtools_remote`, `chrome_devtools_remote_<pid>` or `webview_devtools_remote_<pid>`, nothing else, at most 32, dialled at most 8 at a time. A page id names one of those sockets and a target id (`[A-Za-z0-9._-]{1,64}`), so a call can never reach another socket.
- Any app can bind those names (abstract sockets have no owner without SELinux), so every connection checks its server with SO_PEERCRED before a byte is sent: a `chrome_devtools_remote*` socket must be served by the uid `packages.list` gives `org.chromium.chrome`, a `webview_devtools_remote_<pid>` socket by process `<pid>` itself. A socket that fails is listed in `unreachable` and never receives a URL, an expression or a clear.
- Targets come from the browser target's `Target.getTargets`, with `Browser.getWindowForTarget` for each page (Chromium groups its tabs into windows; the bounds are the window's size in dp), merged with `/json/list` (WebView's `attached`, `visible` and on-screen rectangle). Chromium names a page there by the number of its tab, so each new tab is asked once for its target id (`Target.getTargetInfo`); only the list tells the page's display and session. If the browser target is missing, `/json/list` alone.
- Content comes from one `DOMSnapshot.captureSnapshot` with the computed `display` and `visibility`: the DOM of the page and its same-process frames, which nodes are rendered, their boxes, and the current values of form fields, without running script in the page. The HTML cleaning, the Markdown and text conversion, links, images, forms and the DOM tree are computed here in Go (`golang.org/x/net/html` renders the cleaned HTML).
- Navigation, cookies and storage are DevTools domains: `Page.navigate` (+ `Page.loadEventFired`), `Network.getCookies` / `Network.deleteCookies` for a page, `Storage.getCookies` / `Storage.setCookies` (expired) on the browser target for a site, `DOMStorage.getDOMStorageItems` / `DOMStorage.clear`, `IndexedDB.requestDatabaseNames` / `requestDatabase` (names and object stores, no records), `CacheStorage.requestCacheNames`, `Storage.getUsageAndQuota`, `Storage.clearDataForOrigin`. Chromium answers the storage domains only on a page target (the browser target replies `Internal error`), so a `site` is reached through any open page of the browser, and `not_found` without one.
- A page target answers for its own profile, the browser target only for the default one. So a session is read and cleared through one of its open pages, `not_found` without one. Cookie values never leave the helper there.
- `fetch` is `POST /json/popcan/fetch` on Chromium's socket, `unsupported` when the browser does not know it. It ends when the caller closes the connection.

## App compilation

ART takes the package manager's compilation commands only from root and `shell`, so the one helper that is `shell` also runs them for `packages.dexopt`: `/system/bin/cmd package bg-dexopt-job`, with no argument from the caller. One job runs at a time and a second start joins it; its end is what the command prints (`done`, `cancelled`, anything else `failed`). Killing the command would not stop ART, so a cancel runs `bg-dexopt-job --cancel` and, because a cancel sent before ART registered the job is ignored, repeats it once a second until the job ends, at most 5 times. A cancel ends with the deadline of its request, and a job still running after 2 hours is cancelled and ends as `failed`. The state is in memory only: a restarted helper knows no job, so a cancel is sent once even then, and a start waits for the one ART still runs before it runs its own.

## Waiting downloads

Android's job scheduler takes orders only from root and `shell` too. `downloads.retry` finds the jobs of the downloads provider that wait for a time, and whose app is one of `uids`, in `dumpsys jobscheduler com.android.providers.downloads`, and starts each with `cmd jobscheduler run`, which skips the wait but not the need for a network. Only numbers go into the commands.

## Limits

Every call has a deadline (`timeoutMs`, 10 s by default, at most 30 s; `fetch` 30 s, at most 120 s, a request body up to 512 KiB and an answer up to 1 MiB). DevTools messages are read up to 64 MiB, a snapshot up to 400 000 nodes (`too_large` beyond), `/json/list` and `/json/version` up to 1 MiB, the browser target's messages for the page list up to 4 MiB, request lines up to 1 MiB. Results are capped by `maxBytes` (1 MiB by default, at most 8 MiB): text is cut at a UTF-8 boundary and lists lose their tail, with `truncated:true`. Replies are JSON with `<`, `>` and `&` left as they are, so a result never grows past `maxBytes` by escaping. Each request recovers from a panic and answers `internal`.
