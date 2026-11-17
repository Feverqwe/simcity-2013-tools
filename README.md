# SimCity 2013 Tools

SimCity 2013 Tools includes a Windows setup for SimCity Cleanup and optional UHD interface and world textures. It also includes a command for changing the UI scale.

## Windows setup

Close SimCity, download `SimCity2013-Setup.exe` from [Releases](https://github.com/Feverqwe/simcity-2013-tools/releases), and open it. Setup detects a registered EA app installation. If needed, select the game folder containing `SimCityData` under **Advanced options**.

Choose the components and select **Install**. The UHD options build 2× textures from your game files. Setup downloads the tools and model as needed and keeps the texture cache next to the EXE by default. The first World build can take several hours. Under **Advanced options**, you can choose a different cache or supply completed UI and World builds.

To reuse upscaled textures on another PC, select **More actions → Export textures**, choose the texture groups and save a ZIP. In the other copy of Setup, select **More actions → Import textures** before installing UHD. Setup adds missing images to the selected cache and uses your local game files to build the mod packages.

Reopen setup to change the selection and choose **Apply changes**. To remove a World mod installed separately, select the matching completed World build under **Advanced options** so setup can verify the files and restore the original archives.

## SimCity Cleanup

SimCity Cleanup hides Cities of Tomorrow and sponsored buildings from the build menu, disables the expansion's UI scripts, and skips the startup movie. The main menu shows the base-game logo and loading screens use base-game tips. Cleanup also fixes thought bubble seams, clinic details, and the water pumping station's pollution warning. The expansion's simulation remains installed. The tool builds the mods from your game files and supports the EA app version with Cities of Tomorrow installed.

For command-line use, download `simcity-2013-tools-windows-amd64.exe`. Open PowerShell in the folder containing the download, and run the command with your game's installation path.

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

The optional builder generates separate 2× UI and 3D world mods from your installed game files. Download `simcity-ui-hd-builder.zip` from the release, extract it outside the game directory, and open the `ui-hd` folder inside. Follow the [Windows setup and installation guide](ui-hd/README.md).

## Build the executable from source

Install Go and run `go build .` from the repository root.

See the [Windows setup build guide](installer/README.md) to build the graphical installer.
