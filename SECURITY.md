# Security policy

GoWindowManager runs with macOS Accessibility and Input Monitoring access, so a bug that lets another process or a crafted `gowindowmanager://` URL drive it is a security issue.

## Reporting a vulnerability

Report it privately through [GitHub's private vulnerability reporting](https://github.com/amammay/gowindowmanager/security/advisories/new). This is the one channel open to people outside the project; issues and pull requests are limited to the maintainer. Include the version (`gowindowmanager version`), the macOS version, and the steps to reproduce.

You should get a reply within a week. Fixes land on `main` and in the next release.

## Supported versions

Only the latest release and `main` receive security fixes.
