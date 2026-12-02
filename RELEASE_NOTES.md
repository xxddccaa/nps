# v0.26.42

This security patch fixes client authentication and the permissions for server-side proxy targets. Upgrade nps installations that expose the bridge or allow clients to manage tunnels through the Web UI. The bridge protocol remains compatible with upstream 0.26.x clients.

- Saving an empty client verification key now rejects the entire edit and preserves the previous key. After upgrading, check existing client records for empty keys. Assign each affected client a unique key and update its npc configuration before reconnecting.
- Only administrators can change the destination of a local-proxy tunnel or domain, or change a local-proxy tunnel's mode. Editing a remark preserves the saved local-proxy setting even when the global switch is off.
- The bridge, secret and P2P tunnels, HTTP and SOCKS5 proxies, and IP whitelist authentication now accept credentials containing HTML-special characters as originally entered. If you previously entered an escaped value such as `&amp;` as a workaround for `&`, use the original credential after upgrading.

Downloads include 34 CLI archives for 17 platforms, two Windows GUI ZIPs, `BUILDINFO.txt` and `SHA256SUMS`.

**Windows desktop checks**

CI cross-compiles the GUI. On both Windows x64 and Windows on Arm, verify that self-update leaves one running instance showing v0.26.42, a second launch reuses the existing instance, closing the window leaves a usable tray icon, autostart respects its setting after sign-in, and hidden start keeps the window hidden.
