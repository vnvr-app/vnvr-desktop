**English** · [Tiếng Việt](CONTRIBUTING.vi.md)

# Contributing to VNVR Desktop

The most useful contributions right now:

1. **Report a camera that does not work:** in the app open *Error details*, copy the report and paste it into the *Camera report* issue template.
2. **Report a device that works:** NVR/camera model, firmware, features you tried. Use the *Device compatibility* issue template.
3. **Share redacted API responses** (XML/JSON from ISAPI, Dahua CGI, ONVIF) to serve as test data for the drivers.

## Conventions

- Sign your commits under the DCO: add `Signed-off-by: Name <email>` (`git commit -s`).
- Contributions are licensed under AGPL-3.0. By sending one you also allow the VNVR maintainers to distribute it under other licence terms (needed for app stores and commercial licences).
- One pull request does one thing, with a description and how to test it.
- **Never** put passwords, serial numbers, public IP addresses or real camera pictures into issues, logs or fixtures.
- **Important actions always warn**: every action that changes a device, an account, the network or data (rename, IP, port, password, time, video, restart, activation, bulk changes, deletion…) must open a confirmation dialog before it runs. The dialog names the target (device, address), the old → new values and the risk in plain words (what is lost if it goes wrong, how to recover). Nothing is ever saved silently. Actions that can cut off access also require ticking an "I have…" box before the button is enabled. This applies to both desktop and mobile.
- Security vulnerabilities: **do not open a public issue**, see [SECURITY.md](SECURITY.md).

## Check before merging

CI on GitHub does not run automatically. Run it on your own machine before opening a PR: `scripts/ci-local.sh` (macOS/Linux; add `core` or `ui` to run one part). On Windows, run `go test ./...` in `core/` and `pnpm check && pnpm test` in `ui/`.
