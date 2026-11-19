# Engineering memory

See [AGENTS.md](../AGENTS.md) for source and workflow links. The observations below are historical results from an EA app installation with Cities of Tomorrow.

## Cleanup and launch

- `71b4180` fixed overlap between sponsored and expansion build-menu overrides. Check resource ownership before changing these packages. Buildings already placed are a separate in-game case.
- `1eb3e2f` disabled the expansion UI loader bindings and restored the base-game logo and tips. Attempts to remove or hollow out the expansion archive left startup or menus stuck. The supported cleanup flow keeps the expansion installed.
- The startup override advances past the movie through the game's intro handler. It worked with a normal EA app launch. The separate `-noUpdates` argument produced a black screen.
- Installation and removal distinguish known generated mods from unrelated files with the same names. Preserve this distinction when changing compatibility handling.
- Intermittent menu loading occurred before and after texture tests. EA logs did not establish an authentication cause. The in-game Single Player mode and EA app offline mode are separate controls. No forced-offline launch flag was verified. Reproduce via the normal EA app launch, then vary one setting or package set per test.
- The clinic's two alternate graphic states inherit the hospital's detail rows, including its wellness van query. In an offline test with the original JavaScript and layouts, returning no data for that query left the treatment and waiting-room rows unfinished. Giving the alternate states the normal clinic's rows removed the hospital query and let the panel render. The native game's response in the reported city remains unverified.

## Windows setup

- The packaged Qt window started on the Windows runner with a system-only PATH. Setup found the EA app installation through the Maxis registry key. Checks using the bundled backend on disposable copies covered install, configure, repair of a missing mod package, repeated removal, refusal to replace an unfamiliar package and preservation of original archive hashes.
- SimCity 2013 retains direct component selection and its own texture ZIP format. Selective export and repeat import were verified with a disposable cache. The Qt frontend was synchronized with [SimCity 4 UHD at `81b9640`](https://github.com/Feverqwe/simcity4-hd/commit/81b9640416e3d9f155fdce5163d2d5d03b17cc31).
- Setup installed Cleanup, UHD UI and all World sets from verified builds, then removed UI independently and restored the original World archives on uninstall. A separate fixture ran the bundled builder with the CPU model and reinstalled the assembled World package using the package cache and Python.

## HD UI

- IllustrationJaNai V3detail HAT-L was selected by inspecting portraits, small shadows and larger artwork. AoMR could add stair steps, and TextureDAT2 often traded fine detail for smoother outlines. Contrast and sharpness scores sometimes disagreed with visual inspection. An exploratory Go/ONNX port was dropped.
- Green and red thought bubbles developed rectangular seams when their parts were independently upscaled. `547e7d6` restored stretch slices, `839697e` restored more window and button slices, and `817f320` excluded the remaining thought-bubble variants, overlays and tails. Check these changes before reintroducing assets. The quit dialog's missing center shadow had no confirmed asset-level diagnosis.
- The “Нам нужна энергия!” screenshot shows one-pixel lines at the outer edges and the center joins of the original red bubble at 2×. Its source images agree at the joins. Bilinear sampling with wrap reproduced all four lines, including the outer colored pixels. Keep the repeating axes and extend the edge pixels on the other axes. The game screenshot and the offline model were compared at the same scale.
- For quick visual checks, build one UI texture group with `build.py ui --match` and a separate output filename. Useful probes include the 4K zoning toolbar, advisor portraits and stretchable dialogs. Compare the original image and actual model output at the same UI scale. A larger interface can still be using low-resolution art.

## HD World

- When comparing World build reports, distinguish DBPF resources from texture sections, faces and unique images. Early WSL model runs included one face per detected six-face container. The later full build included all supported faces.
- One RW4 resource can hold several texture sections. Keep each resource in one set, preserve non-texture sections and retain the original mip levels. The tested six-face containers held one complete mip chain per face. Some represented separate terrain materials.
- Raster resources can represent decals, material maps or masks. Decal classification uses game dictionaries. Use the channel semantics to guide upscaling and encoding. Small textures can encode palettes or material parameters. Format codes `0x32` and `0x74` refer to L8 and four-channel float respectively.
- The water tower (`e3fa0101`) and public library (`757273ab`) use BGRA8 facade palettes with one 512×16 mip. Building shaders address their fixed texel grid. Sampling the old HD palettes at the original material coordinates produced purple or pink where the stock palettes returned muted colors. Preserve these lookup textures at their original resolution and pixel values. See the [OpenSCP facade shader analysis](https://github.com/FluffyChi-Xing/fluffy-open-scp/blob/master/docs/re/building-facade-engine-analysis.md).
- Four RW4 IDs were shared by Graphics and DLC0. Their small DLC0 versions remained original. A Raster resource with instance `c468685a` had distinct supported images in Game and DLC0. The `conflicts` set preserves each version's archive name and precedence. Keep backups reversible.
- The live Windows runner used incremental experimental packages and later archive copies. The release-style build and installer checks ran against copies in WSL. Rollback restored the original archive SHA-256 values while leaving decals installed. The runner may still use experimental filenames or backup suffixes.
- Red flashing lights were observed with World disabled, and menu symptoms occurred at different points in testing. No specific texture regression was isolated. Test the suspect set first. A stock World comparison requires restoring the original archives as well as removing overlays. Keep the UI installation consistent across captures.
- `v1.3.0` could leave the installer unable to recover if interrupted or if EA repair restored only some archives. `d26bbe0` fixed this for `v1.3.1`. Checks covered retry, rollback, repeated commands and refusal to replace unfamiliar archive bytes.
- UI and World share cached native model output for identical RGB inputs. Their prepared textures keep their own alpha handling and formats. The migrated World cache reproduced the installed cubemap overlay SHA-256 in WSL without loading the model.

## Regression catalog

| Scenario | How to check | Expected behavior |
| --- | --- | --- |
| Resident thought bubbles | Sample the original and patched artwork at 2× across the fixed edges of all five moods and the disaster style. In the Windows game, compare short and long messages at the same UI scale. | Internal joins have continuous opacity, and no colored lines appear outside the outline. |
| Stretchable UI | Open dialogs with stretchable frames or headers at different widths where possible. Compare with the original at the same UI scale. | Edges and backgrounds join without new gaps. |
| Clinic information | Exercise both alternate clinic states with the original layouts and a simulated missing wellness van response. In the game, compare a normal clinic with clinics in other states. | The clinic shows its own status, patients, waiting room and ambulance information. |
| Water pumping station | Exercise the warning below and above its pollution threshold. | Moderate contamination triggers the warning. |
| World texture build | Build affected sets from original archive copies. Inspect decoded dimensions, resource IDs, original mip chains and face order where applicable. | Supported replacements are 2×, original mips remain readable, and independently installed sets do not overlap. |
| Building facade palettes | Build `rw4` from clean archives and check the water tower and public library palette IDs against the resulting package. For visual comparison, inspect both buildings at the same camera position, zoom and time of day. | The game uses the original palettes and the other supported textures still receive HD replacements. |
| Duplicate World IDs | Build `conflicts` and re-read affected resources in each patched archive. | Resource IDs and archive names are preserved, distinct variants remain distinct, and untouched variants retain their bytes. |
| Interrupted World installation | Install an unrelated set on a disposable game copy. Interrupt `conflicts` between archive replacements, then test retry and rollback from separate copies of the mixed state. | Retry completes installation, rollback restores original hashes, and both preserve the unrelated set. An archive with unfamiliar bytes is left untouched. |
| Portable Setup | Inspect the packaged runtime and start Setup in Windows with a system-only PATH. Install selected components on a disposable game copy, change the selection, and remove them. For cache transfer changes, export selected groups and import the ZIP twice into a disposable cache. | Setup starts without an external Qt install, applies the selected components, and restores original archive hashes on removal. Import adds the selected textures and can be repeated. |

## Open issue

An external write during a World build can leave the `conflicts` patcher with stale DBPF index offsets. The copy checksum covers source bytes at copy time. Use stable archive copies for builds. To investigate the race, replace a scratch archive between scan and copy and check whether generated entries still point to the expected resource IDs.
