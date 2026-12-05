# SimCity 2013 Tools

SimCity 2013 Tools provides SimCity Cleanup, optional higher-resolution interface and world textures, and a command for changing the UI scale. See the notes for your release to check which features are available.

## Windows setup

Close SimCity and open `SimCity2013-Setup.exe` if it is available in the [release downloads](https://github.com/Feverqwe/simcity-2013-tools/releases). For releases without Setup, use the [Cleanup command](#simcity-cleanup) and the [manual texture builder](#hd-textures), or [build Setup from source](installer/README.md).

Setup detects a registered EA app installation. If needed, select the game folder containing `SimCityData` under **Advanced options**. Hiding Cities of Tomorrow content requires the expansion.

Open **Advanced options** to choose Cleanup, interface and world texture components or a different cache folder. Hiding Cities of Tomorrow content is optional and starts unchecked. Setup downloads the tools and model as needed and keeps the texture cache next to the EXE by default. The first world texture build can take several hours.

**Offline mode (preview)** starts Single Player with a local profile and blocks external game connections. The EA app still handles launch and licensing. Keep your EA app sign-in saved and choose **Play offline** before launching SimCity. If the EA app prompts you to sign in, reconnect first. [EA app offline mode](https://help.ea.com/en/articles/platforms/play-games-offline-ea-app/)

Clear **Offline mode (preview)** in Setup and choose **Apply changes** to restore the original game files and startup behavior.

Setup checks available space for the game files and texture cache before preparing a build. If a download temporarily fails, choose **Retry** in the progress window to retry that download and reuse the files already prepared.

To reuse textures on another PC, select **More actions → Export textures** and save the groups you want to a ZIP. **Original upscaled PNGs** can be reused when building interface or world textures. In the other copy of Setup, select **More actions → Import textures** before installing. Setup adds missing images to the selected cache and uses your local game files to build the mod packages.

Reopen Setup to change your selection. Clear an installed option and choose **Apply changes** to remove it. To remove all components installed by Setup, choose **More actions → Remove mod…**. Removal works offline and keeps the texture cache. If Setup closes while applying changes, reopen it with the game closed to recover the previous installation.

## SimCity Cleanup

SimCity Cleanup hides Cities of Tomorrow and sponsored buildings from the build menu, disables the expansion's UI scripts, and skips the startup movie. The main menu shows the base-game logo and loading screens use base-game tips. Cleanup also fixes thought bubble seams, clinic details, and the water pumping station's pollution warning. The expansion's simulation remains installed. The tool builds the mods from your game files and supports the EA app version with Cities of Tomorrow installed.

For command-line use, download `simcity-2013-tools-windows-amd64.exe` from [Releases](https://github.com/Feverqwe/simcity-2013-tools/releases). Close SimCity, open PowerShell in the folder containing the download, and run the command with your game's installation path.

```powershell
.\simcity-2013-tools-windows-amd64.exe 'D:\EA\SimCity'
```

Use `-check` before the path to print the generated package checksums without installing anything. Use `-remove` before the path to uninstall. Both commands need access to the original game archives.

```powershell
.\simcity-2013-tools-windows-amd64.exe -check 'D:\EA\SimCity'
.\simcity-2013-tools-windows-amd64.exe -remove 'D:\EA\SimCity'
```

Buildings already placed can remain on the map. Use a new city to check the build menu and resident bubbles.

## UI scaling on 4K displays

Close SimCity and run the scale command from the folder containing the executable. It uses the current Windows user's preferences.

```powershell
.\simcity-2013-tools-windows-amd64.exe -ui-scale 2
```

Use `1` for the default scale or `3` for a larger interface. The command saves a backup beside `Preferences.prop` before changing it. If the preferences file is missing, start SimCity once and close it.

## Black screen at launch

On the tested EA app installation, launching SimCity with `-noUpdates` produced a black screen. Remove that argument from the EA app's advanced launch options if you added it. The startup movie patch works with the normal EA app launch.

## HD textures

The optional builder generates separate 2× UI and 3D world mods from your installed game files. Download `simcity-ui-hd-builder.zip` from the release, extract it outside the game directory, and open the `ui-hd` folder inside. Follow the [manual build and installation guide](ui-hd/README.md).

## Build the executable from source

Install Go 1.25 or later and run `go build .` from the repository root.

See the [Windows setup build guide](installer/README.md) to build the graphical installer.
