# Claude browser runtime libraries

The existing Debian Bookworm image chain remains:

`go-node-python.base.Dockerfile` → `claude.base.Dockerfile` → `claude.Dockerfile`.

The Claude-specific base installs 20 Chrome runtime-library packages with
`--no-install-recommends`, resolving transitive dependencies through Debian apt.
This includes GLib explicitly, alongside the runtime libraries used by Codex.
The generic development base is not widened with browser dependencies. Apt
caches and package lists are cleaned in the same layer, before Claude installation.

No Chrome executable, Playwright, additional font collection, driver, service,
GPU support or security permission is added. The browser remains separately
managed in the agent's persistent HOME. Authentication, sessions, chat bindings
and per-thread seccomp selection are unchanged; libraries alone do not enable
Chrome's sandbox.

The existing build-context test checks the generated source recipes and image
parents. Installed binaries need regenerated embedded build assets through the
normal upgrade/build path, then an image rebuild and selected idle-container
refresh. A custom external recipe does not automatically inherit this change.

Source validation is not fresh-image acceptance. On the intended host, verify
Chrome's version and `ldd` dependencies as the non-root container user, then use
a fresh disposable browser profile with sandboxing required and clean it up.
Do not fall back to `--no-sandbox` or grant additional capabilities.
Record actual Debian package versions and image-size impact when built; the
earlier Ubuntu Codex size measurement does not establish this image's size.
