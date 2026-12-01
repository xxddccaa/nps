# v0.26.40

This release adds Windows NPC GUI downloads for amd64 and arm64 and fixes
connection handling and access controls in NPS/NPC. The wire protocol stays at
0.26.0, compatible with upstream 0.26.x clients.

- **Windows GUI:** Download `npc-gui-windows-amd64.zip` for x64 Windows or
  `npc-gui-windows-arm64.zip` for Windows on Arm. Each ZIP contains
  `npc-gui.exe` and `LICENSE`. The GUI now distinguishes authentication failures
  from retryable network errors, masks keys in logs and verifies update packages.
- **Server and CLI:** Reconnecting a client no longer lets the old connection
  close the new session. This release also fixes tunnel startup and shutdown,
  P2P connection handling, and configuration and domain ownership checks.
- **Upgrade notes:** An empty `public_vkey` disables public registration. If
  registration is required, configure a random key instead of the legacy `123`.
  Web management changes require POST; update any automation that sends GET for
  these actions. Back up your configuration and state before upgrading.
- **Downloads:** 34 CLI archives for 17 platforms, two GUI ZIPs, `BUILDINFO.txt`
  and `SHA256SUMS`. Use `SHA256SUMS` to check your download.

**Windows verification:** The GUI is cross-compiled. On both Windows x64 and
Windows on Arm, check that a second launch reuses the first instance, closing
the window leaves the tray icon usable, autostart respects its setting after
sign-in, hidden start does not show a window, and self-update installs the
matching architecture and preserves client settings. CI does not run these
desktop checks. This release does not deploy or restart existing services.
