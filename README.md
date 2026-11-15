# SimCity 2013 Tools

SimCity 2013 Tools includes SimCity Cleanup, a Windows command for changing the UI scale, and an optional HD texture builder for the interface and 3D world.

## SimCity Cleanup

SimCity Cleanup hides Cities of Tomorrow and sponsored buildings from the build menu, disables the expansion's UI scripts, and skips the startup movie. The main menu shows the base-game logo and loading screens use base-game tips. Cleanup also fixes thought bubble seams, clinic details, and the water pumping station's pollution warning. The expansion's simulation remains installed. The tool builds the mods from your game files and supports the EA app version with Cities of Tomorrow installed.

Download `simcity-2013-tools-windows-amd64.exe` from [Releases](https://github.com/Feverqwe/simcity-2013-tools/releases). The executable runs on 64-bit Windows and requires no additional runtime.

Close SimCity, open PowerShell in the folder containing the download, and run the command with your game's installation path.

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
