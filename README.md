# MAXsys

MAXsys is a Windows x64 installer and manager for Max's vatSys plug-ins. It checks this repository for catalogue changes and includes an offline catalogue and packages in the installer.

## Use MAXsys

1. Download the [MAXsys installer](https://github.com/maxbelbin/MAXsys/releases/latest) and open MAXsys from the Start menu.
2. Check the selected vatSys profile. Use **Browse** to choose the folder containing `Profile.xml` if you use a different profile. The Australia profile is usually under `Documents\vatSys Files\Profiles\Australia`.
3. Close vatSys. Select a mod and choose **Install**, **Update**, **Repair**, or **Remove** as appropriate. Reopen vatSys with the same profile to load changes.

The launcher checks the catalogue on startup and with **Refresh**. It marks updates when a newer version is published. For profile plug-ins, it also detects an updated ZIP published at the same version. Installed versions, profile backups and removal are handled on the PC. **Manage install** adopts a matching existing plug-in. MAXsys saves differing files and restores them on managed removal.

AO Sweatbox and Aura Intro open their own installers for Windows settings and the connector. Removing AO Sweatbox opens its uninstaller for all AO profiles on this account. In Aura Setup, choose **Restore previous setup**. If you previously copied Smooth Tracks into vatSys's global `bin\Plugins` folder, remove that copy before installing it into a profile.

## Maintain the catalogue

Edit [`catalog.json`](catalog.json) in GitHub. Keep each plug-in's `id` stable and use these states.

| State | Effect |
| --- | --- |
| `available` | Shows an installable release. Use `version`, `download_url`, `sha256` and the exact ZIP `files` list. |
| `in-progress` | Shows progress in `notes`. |
| `retired` | Shows the reason in `notes` and keeps removal available for users who already installed the plug-in. |

For a new plug-in release, upload a ZIP to a new GitHub Release tag, then edit that entry in `catalog.json`. Place profile files at their intended paths under `Plugins/` in the ZIP and update `files` if the contents change. Existing delegated installers (AO Sweatbox and Aura Intro) use the file lists shown in their catalogue entries. Set `download_url` to the tagged release asset, and paste its SHA-256 into `sha256`. In PowerShell, run `Get-FileHash -Algorithm SHA256 .\my-plugin.zip`. The app verifies the checksum before installing.

## Build MAXsys

You need Go 1.24 or newer, Python 3.11 or newer and NSIS 3.11 or newer with x64 Unicode stubs. These commands use a POSIX shell and can cross-build Windows from Linux.

```sh
python3 tools/fetch_bundled.py
go test ./...
mkdir -p dist
GOOS=windows GOARCH=amd64 CGO_ENABLED=0 go build -buildvcs=false -trimpath -ldflags '-s -w -H=windowsgui' -o dist/MAXsys.exe ./cmd/maxsys
cp README.md dist/README.txt
makensis installer/MAXsys.nsi
```

The pinned bundle carries the seed releases. To rebuild it from original packages, place the files listed in `tools/catalog.json` in an input folder and run `python3 tools/bundle.py path/to/releases`. The public catalogue can change independently of that bundle. The MAXsys installer is unsigned.
