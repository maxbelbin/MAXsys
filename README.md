# MAXsys

Created by Max Belbin.

MAXsys is a Windows x64 installer and manager for Max's vatSys plug-ins. It checks this repository for catalogue changes and includes an offline catalogue and packages in the installer.

## Use MAXsys

1. Download the [MAXsys installer](https://github.com/maxbelbin/MAXsys/releases/latest) and open MAXsys from the Start menu.
2. Check the selected vatSys profile. Use **Browse** to choose the folder containing `Profile.xml` if you use a different profile. The Australia profile is usually under `Documents\vatSys Files\Profiles\Australia`.
3. Close vatSys. Select a mod and choose **Install**, **Update**, **Repair**, or **Remove** as appropriate. Reopen vatSys with the same profile to load changes.

From version 1.2.0, an installed copy of MAXsys checks for a launcher update on startup. It verifies a newer installer, installs it for the current Windows user and reopens MAXsys. The app remains available when the update server cannot be reached.

Use the status dropdown to show **All**, **Installed**, **Available**, **Updates**, **In progress**, **Retired** or **Needs attention**. Search works within the selected view. MAXsys checks the plug-in catalogue on startup, every five minutes while idle, and when you click **Refresh**. It marks updates when a newer version is published. For profile plug-ins, it also detects an updated ZIP published at the same version. Installed versions, profile backups and removal are handled on the PC. **Manage install** adopts a matching existing plug-in. MAXsys saves differing files and restores them on managed removal.

AO Sweatbox and Aura Intro open their own installers for Windows settings and the connector. Removing AO Sweatbox opens its uninstaller for all AO profiles on this account. In Aura Setup, choose **Restore previous setup**. If you previously copied Smooth Tracks into vatSys's global `bin\Plugins` folder, remove that copy before installing it into a profile.

## Maintain the catalogue

Open [`catalog.json`](catalog.json) in GitHub, click the pencil to edit it, then commit the change to `main`. The launcher reads the catalogue on its next check. Keep each plug-in's `id` stable, even if you rename it. The order of the `plugins` array controls the order in MAXsys.

| State | What people see |
| --- | --- |
| `available` | Shows a release for installation. Use `version`, `package`, `download_url`, `sha256` and the exact ZIP `files` list. |
| `in-progress` | Appears under **In progress**. Use `notes` to share a development update. |
| `retired` | Appears under **Retired**. Use `notes` to explain why. Users can still remove an installed copy. |

For a planned plug-in, add an entry like this to `plugins` with your own ID and name. You can fill in the details and release fields when you have them.

```json
{
  "id": "my-next-plugin",
  "name": "My Next Plug-in",
  "state": "in-progress"
}
```

Edit `name`, `category`, `description`, `hint` and `notes` to change what MAXsys displays. Use `keywords` for extra search terms, such as `"keywords": ["weather", "QNH"]`. To hide a retired plug-in from the general list, set `"hidden": true` on its entry. To take it out of the catalogue entirely, delete its entry from `plugins`. People with a MAXsys-managed installation can still find it under **Installed** and remove it. AO Sweatbox is currently listed as retired.

### Publish a plug-in release

Publish each new vatSys plug-in and each plug-in update to MAXsys as part of its release.

1. Name the ZIP `<id>.zip` and place profile files under `Plugins/` at their intended paths. Commit it under `packages/` or upload it to a [GitHub Release](https://github.com/maxbelbin/MAXsys/releases). AO Sweatbox and Aura Intro use the file lists shown in their existing catalogue entries.
2. In `catalog.json`, set `state` to `available`, enter the three-part `version`, set `package` to `packages/<id>.zip`, and list the exact ZIP paths in `files`. Set `download_url` to the tagged release asset or the repository’s raw `main/packages/<id>.zip` URL.
3. Get the ZIP checksum in PowerShell with `Get-FileHash -Algorithm SHA256 .\my-plugin.zip`, then put the lowercase value in `sha256`. MAXsys verifies the checksum before installing.

From the repository root, run `go test ./internal/feed -run '^TestRepositoryCatalogue$' -count=1` to check the edited catalogue before publishing it.

## Publish a MAXsys installer update

1. Set the new version in `internal/appinfo/appinfo.go` and `installer/MAXsys.nsi`, then build the Windows installer.
2. Attach `MAXsys-Setup-vX.Y.Z.exe` to the GitHub Release tagged `vX.Y.Z`. Publish the release before editing the update feed.
3. Update `version`, `download_url` and `sha256` in [`launcher.json`](launcher.json). This opts the installer into automatic updates on the next MAXsys startup. The feed and installer must use the same three-part version.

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
