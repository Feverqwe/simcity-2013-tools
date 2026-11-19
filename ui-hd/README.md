# SimCity (2013) HD texture builder

Build and install separate 2× UI and 3D world texture mods from your own SimCity installation. The manual builder uses the IllustrationJaNai V3detail HAT-L model.

## Set up on Windows

Install [64-bit Python 3.12 for Windows](https://www.python.org/downloads/windows/) and open PowerShell in the extracted `ui-hd` folder containing `build.py`. Keep this folder outside the game installation. For CUDA generation, use a compatible NVIDIA driver.

Create a virtual environment and install PyTorch and the builder dependencies. This example uses CUDA 12.8.

```powershell
py -3.12 -m venv .venv
$python = '.\.venv\Scripts\python.exe'
& $python -m pip install torch torchvision --index-url https://download.pytorch.org/whl/cu128
& $python -m pip install -r requirements.txt
& $python -c "import torch; print(torch.cuda.is_available())"
```

For a different CUDA build, use the Windows/Pip command from the [PyTorch installer](https://pytorch.org/get-started/locally/) with `& $python -m pip`. If the CUDA check prints `False`, choose a compatible PyTorch build or generate on CPU. For a CPU-only setup, use `https://download.pytorch.org/whl/cpu` as the PyTorch index and substitute `--device cpu` in the build commands. A full CPU build can take substantially longer.

Download [IllustrationJaNai_V3detail.zip](https://github.com/the-database/MangaJaNai/releases/download/3.0.0/IllustrationJaNai_V3detail.zip) into the builder folder. Keep it as a ZIP file.

Use the same `--cache` directory for UI and World builds to reuse generated
textures where possible. Keep the cache outside the game and build output
directories. Use `--weights` if you keep the model ZIP in a different folder.

Set the game path to the directory containing `SimCityData`.

```powershell
$game = 'D:\EA\SimCity'
```

## Build the UI package

```powershell
& $python .\build.py ui --game $game --device cuda
```

If interrupted, rerun the same command with the same cache to reuse generated textures.

For a quick test, build a preview with a separate filename. Remove the preview before installing the full package.

```powershell
& $python .\build.py ui --game $game --device cuda --match Advisor_Male_Roads.png --output IllustrationJaNai-preview.package
```

## Install and remove the UI package

Close SimCity and copy the completed full package into `SimCityData`. When replacing an earlier UI build at the same path, remove that package first.

```powershell
$mod = '000_Codex_UI_IllustrationJaNai.package'
$target = Join-Path (Join-Path $game 'SimCityData') $mod
[System.IO.File]::Copy((Join-Path (Get-Location).Path $mod), $target, $false)
```

Launch SimCity normally. To uninstall, close the game and remove the copied package from `SimCityData`.

If the builder reports a missing package or resource, check that the game path is correct and the installation is complete.

## Build the World mod

Build from original SimCity archives. If the `conflicts` set is installed, uninstall it using the original build first. Keep the input archives stable throughout the build by using a clean copy or waiting for any EA app update or repair to finish. Allow several gigabytes of free space and choose a new output directory outside the game folder.

```powershell
& $python .\build.py world --game $game --device cuda --output .\world-hd
```

If interrupted, rerun the command with the same cache location. If the output directory already exists, choose a new one. Keep the completed build folder for installation and rollback.

To build a subset, add `--sets` followed by the set names. For available names, run `& $python .\build.py world --help`.

## Install and remove the World mod

Close SimCity. If replacing an installed build, uninstall it using its own build folder first. To install all sets available in the new build, run the install command.

```powershell
& $python .\install-world.py install --game $game --build .\world-hd
```

To remove them, use the same build folder. Keep the original archive backups in `SimCityData` until uninstall finishes.

```powershell
& $python .\install-world.py uninstall --game $game --build .\world-hd
```

For a staged test, add `--sets` with the names you want to install.

```powershell
& $python .\install-world.py install --game $game --build .\world-hd --sets rw4
```

Use the same selection to remove only that set.

```powershell
& $python .\install-world.py uninstall --game $game --build .\world-hd --sets rw4
```

If an install or uninstall is interrupted, close the game and rerun the same command with the same build and set selection. To roll back an interrupted install, run `uninstall` for those sets.

If the script reports an interrupted Setup operation, reopen SimCity 2013 Setup with the game closed and allow recovery to finish before running the manual command again.

UI and World can be installed or removed independently.
