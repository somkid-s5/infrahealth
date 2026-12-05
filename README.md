# InfraHealth

**Read-only infrastructure health checks for Windows operations teams**

![InfraHealth product cover](assets/readme/cover.svg)

[Interactive demo](https://somkid-s5.github.io/infrahealth-showcase/#demo) · [Download public preview](https://github.com/somkid-s5/infrahealth/releases/tag/v1.1.4-preview) · [Thai documentation](README.th.md)

![Windows](https://img.shields.io/badge/Windows-10%20%2F%2011-0078d4) ![Go](https://img.shields.io/badge/Go-Backend-00add8?logo=go) ![Svelte](https://img.shields.io/badge/Svelte-Frontend-ff3e00?logo=svelte)

## Overview

InfraHealth consolidates daily infrastructure health checks, exceptions, historical results and report exports into a native Windows desktop workspace. It is designed for read-only operations rather than automated remediation. The public edition starts with an empty configuration, so it does not require organizational data.

**Release status:** v1.1.4 Public Preview, Windows x64. The installer is unsigned and clean-machine installation remains unverified. See the release page for the installer and published checksum.

## Features

| Check family | Scope |
| --- | --- |
| Server memory | Windows and Linux memory checks |
| Active Directory | Domain controller reachability, services, replication, DNS and time |
| Oracle Database | Listener, instance, tablespaces and optional filesystem checks |
| Hardware | Controller and component status exposed by the target |
| Service checks | SSH host/filesystem checks, SFTP file arrival and HTTP API checks |

- Configure independent targets and credential profiles.
- Run one target, a checker family or the enabled morning-round targets.
- Review exceptions, historical results and report exports locally.
- Verify SSH/SFTP host fingerprints before accepting a new host.

## Product screenshots

| Dashboard | Systems |
| :---: | :---: |
| ![Dashboard](docs/images/dashboard.webp) | ![Systems](docs/images/systems.webp) |

| History |
| :---: |
| ![Check history](docs/images/history.webp) |

All screenshots and the [52-second walkthrough](https://somkid-s5.github.io/infrahealth-showcase/media/walkthrough.mp4) use demonstration data.

## Tech stack

Go (toolchain specified in [go.mod](go.mod)), Wails v2, Svelte and SQLite. The application uses local persistence and encrypted credential storage.

## Getting started

1. Download the Windows public preview and verify its published SHA-256 checksum.
2. Install on Windows 10 or 11 x64. Review any unsigned-publisher warning.
3. Open Settings, add a target and create a least-privilege credential profile if required.
4. Test connectivity, confirm host fingerprints for SSH/SFTP, then run checks.

See the [quick-start guide](https://somkid-s5.github.io/infrahealth-showcase/docs/quick-start.html) for details.

## Local development

Install the Go toolchain declared in the manifest and Node.js for the frontend.

```powershell
npm ci --prefix frontend
go test ./...
npm test --prefix frontend
npm run check --prefix frontend
```

For Windows release packaging, including WebView2 and NSIS requirements, see [release documentation](docs/release/README.md).

## Verification and limitations

[GitHub Actions](https://github.com/somkid-s5/infrahealth/actions) contains the current CI evidence. Check results depend on target availability, permissions and exposed data. Read-only operation does not replace monitoring, backups or incident response.

## Related projects

[Public showcase](https://github.com/somkid-s5/infrahealth-showcase) · [Engineering portfolio](https://www.smart-th.com)
