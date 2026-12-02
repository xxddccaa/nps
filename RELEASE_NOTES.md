# v0.26.41

This release fixes bugs found in a code review of v0.26.40: settings that were
changed or lost without the user asking, tunnels reported as started when they
were not, and crashes and hangs in connection handling. The wire protocol stays
at 0.26.0, compatible with upstream 0.26.x clients.

- **Web management:** Editing only the remark of a tunnel no longer resets its
  listen address to all interfaces when multi-IP is off. Editing or adding a
  tunnel or domain no longer silently moves it to another client when the
  client list has more than 999 entries.
- **Tunnel startup:** A TCP, UDP, SOCKS5, HTTP proxy or file tunnel is reported
  as started only after its port is bound. A bind failure, for example a
  `server_ip` that is not a local address, now reaches the Web page or npc as an
  error instead of "success" for a tunnel that never listened.
- **nps:** A corrupt `conf/global.json` is no longer overwritten with defaults
  from `nps.conf` at startup. nps now exits and names the file, and leaves it
  unchanged.
- **Connections:** Closing a mux while a new connection is being delivered can no
  longer crash the process with "send on closed channel". Closing the HTTPS
  listener that shares the bridge port no longer leaves its accept loop spinning
  and flooding the log. The mux packet queue no longer loses packets when
  several senders grow it at once, and its data races are fixed.
- **npc:** A config section whose target is `localhost:...`, or that mentions
  "host" in a comment or value, is no longer taken for a domain proxy; only a
  `host=` key does that. On Linux and macOS, `npc install` now registers the
  service on the installed binary instead of the unpacked directory.
- **Windows GUI:** After a self-update the new process waits for the old one to
  exit before starting, instead of relying on a fixed 800 ms delay.
- **macOS and Linux GUI:** A second GUI instance exits with a message instead of
  overwriting the first one's client list. Only Windows builds are published.
- **Release checks:** The GUI Go tests and the front-end tests must now pass
  before a release can be published.
- **Upgrade notes:** nps now refuses to start on an empty or unparsable
  `global.json`; fix or delete the file. If an npc config contains a tunnel that
  cannot bind, npc now receives a failure for it and its temporary client is
  disconnected, where before the failure was silent. Back up your configuration
  and state before upgrading.
- **Downloads:** 34 CLI archives for 17 platforms, two GUI ZIPs, `BUILDINFO.txt`
  and `SHA256SUMS`. Use `SHA256SUMS` to check your download.

**Windows verification:** The GUI is cross-compiled. On both Windows x64 and
Windows on Arm, check that self-update leaves exactly one running GUI that shows
the new version, a second launch reuses the first instance, closing the window
leaves the tray icon usable, autostart respects its setting after sign-in, and
hidden start does not show a window. CI does not run these desktop checks. This
release does not deploy or restart existing services.
