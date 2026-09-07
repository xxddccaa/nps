# v0.26.39

Fix the receive-queue shutdown race that can leave NPS/NPC readers spinning in
runtime.Gosched after a connection closes, causing sustained CPU consumption.

- Serialize receive queue operations and block empty readers on notifications.
- Wake readers on stop/deadline updates; make stop idempotent and preserve
  buffered delivery on peer close.
- Synchronize connection/window close flags and release receive buffers safely.
- Point CLI updates to xxddccaa/nps and select the correct Linux ARM archive.
- Publish both CLI binaries for all 17 upstream target platforms (34 archives),
  with source/build information, SHA256SUMS and GPL-3.0 license copies.

Validation: race-detector queue/window regressions with 10,000 close races each;
updater/config/proxy tests; Linux amd64 binary TCP/HTTP forwarding, 10,000 short
connections plus abrupt closes, server restart/reconnect and idle observation.
Other targets are cross-compiled, not hardware-tested. Core protocol: 0.26.0.

Source baseline: yisier/nps 0.26.38 at
e974cfbff6c2f6731f0b971152dd302c851b570f. This release does not install or restart
any existing deployment. Source and binary redistribution remain under GPL-3.0.
