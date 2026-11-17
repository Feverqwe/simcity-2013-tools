# SimCity (2013) HD texture builder

Build separate UI and 3D world texture mods from your own SimCity installation. Both use IllustrationJaNai V3detail HAT-L and produce 2× textures. Download the model weights separately.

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

Use the same `--cache` directory for UI and World builds to reuse model output
when the input image matches. Each build keeps its prepared textures separate.
Keep the cache outside the game and build output directories. Use `--weights`
if you keep the model ZIP in a different folder.

Set the game path to the directory containing `SimCityData`.

```powershell
$game = 'D:\EA\SimCity'
```

## Build the UI package

```powershell
& $python .\build.py ui --game $game --device cuda
```

Wait for the `Built ... overrides` message. If interrupted, rerun the same command from the same folder to reuse generated textures.

For a quick test, build a preview with a separate filename.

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

Launch SimCity normally. To uninstall, close the game and remove `000_Codex_UI_IllustrationJaNai.package` from `SimCityData`. SimCity will read its original textures again.

If the builder reports a missing package or resource, check that the game path is correct and the installation is complete.

## Build the World mod

Start from an installation with its original SimCity archives. The `conflicts` set updates game archives. If it is installed, uninstall it first using the build you installed from. The World build needs several gigabytes of free space. Choose a new output directory outside the game folder.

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

To remove them, use the same build folder. Keep any original archive backups in `SimCityData` until uninstall finishes.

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

UI and World can be installed or removed independently.
