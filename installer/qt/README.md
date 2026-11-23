# Reusable Qt setup window

## Build and run

Build this project with CMake 3.21 or later, a C++23 compiler and Qt 6.5 or
later with Widgets. Pass the backend executable and the JSON product manifest
to `Setup-UI` in that order. The backend can be implemented in any language that can
communicate over standard streams. See [the SimCity manifest](../setup.json)
for an example. The manifest and backend should come from a trusted package.

## Product manifest

The manifest needs a `product` display name. Optional `paths` describe
directory inputs with an `id`, a `label`, and a `browse` title.
Set `inspectOnChange` on the product directory to inspect a new selection.
A `default` may start with an environment variable placeholder such as
`${LOCALAPPDATA}`. Packaged setup supplies `${SETUP_EXE_DIR}` as the
directory containing the setup EXE or app bundle. Mark a path `required` to prompt for a
value if it is empty when the user starts an installation or configuration.

Use `options` for checkboxes and dropdowns. A checkbox has an `id`, `label`, and boolean `default`. An optional
`group` starts a titled group. An optional `requires` names a preceding
checkbox. Dependent options are disabled when their parent is off. An option
can specify `backendId` for backend arguments and installed settings.
Dependencies continue to use `id`. An option can specify a `target` to show
only for that inspected product variant. For checkboxes, use `targetLabels`
to override the label for individual variants.

For a dropdown, provide a `values` array of string `value` and `label`
pairs and a string `default`. Optionally map system UI language codes to
dropdown values in `localeDefaults`. If `localeDefaultFiles` lists files,
the localized default requires all those files beside the manifest or all
beside the setup executable.

To share a manifest across systems, use `platforms` overrides keyed by
`windows` or `macos` at the top level, on `displayResolution`, or on
individual paths and options. Use `platform` on a path or option to show
it only on that system.

The optional `displayResolution`
object adds a display mode picker with a flag `id`, an optional `label`,
and a `fallback` in `WIDTHxHEIGHT` format or `auto`. Set `automatic` to offer
Automatic alongside fixed modes when the backend accepts `auto`. Provide a
`values` array of resolution strings to add fixed options, and set `editable`
to accept a custom size.

Set `artwork` and `icon` to image paths relative to the manifest for a
branded header and window icon. Set `artworkHasTitle` if the header image
already includes the product title. Set `showOptions` to show component choices
on the start screen. Set `removePrompt` for a product-specific removal
confirmation. Set `completionUrl` and `completionAction` to offer a button
that opens a URL after installation or configuration. The optional
`sessionLogDirectory` is an absolute path for a separate log
file per run and can contain environment variables in `${NAME}` form.

An optional HTTPS `projectUrl` adds a footer link with the label `projectLinkText`.
With `checkForUpdates` enabled and an HTTPS `projectUrl` set, setup calls
the backend's `check-update` command in the background. The command prints
a newer release tag on stdout, or nothing if no update is available. Setup
offers to open that tag on the project's releases page.

## Backend commands

The window invokes the backend with `inspect` at startup and `install` on
request. Set `backendArgs` to prefix those commands (for example,
`["setup"]` to select a subcommand). Nonempty path inputs become `-ID PATH`
arguments. Set `detectTarget` for a product with multiple variants.
Its inspection must report a variant before setup will pass
`-target=VARIANT` to commands that change the installation.
Set `reconfigure` when the backend supports `configure` and
`remove`. Both `install` and `configure` also receive the display resolution
as `-ID WIDTHxHEIGHT` or `-ID auto`, enabled dropdowns as `-ID=VALUE`, and all checkbox
options for the selected target as `-ID=true` or `-ID=false`. A disabled checkbox sends false.

## Texture archives

Set `textureArchives` to offer import and export in **More actions**. Setup
also offers export when installation or configuration completes with
`installed` or a `handoff` with a folder. Both actions open a file picker
and then a separate progress dialog. The backend receives
`import-textures` or `export-textures` with `-archive PATH` and any selected
`-cache PATH` and `-game PATH`. Set `textureArchiveName` to suggest a ZIP
filename for export.
Set `textureExportSelection` to choose archive contents before selecting the
export file. Setup calls `list-textures` with the selected cache and game paths. The
backend returns a `texture-groups` event with a `groups` array containing an
`id`, `label` and `prepared` flag for each available group. Prepared groups
are initially selected. Export receives the selected IDs in `-groups` as a
comma-separated list.

## Backend events

Send one UTF-8 JSON object per line on stdout and diagnostics to stderr.
The `check-update` command uses the plain-text format described above.

| Event `type` | Payload and behavior |
| --- | --- |
| `field` | `field` is a path ID and `path` is the value to display. An empty value clears the field. |
| `target` | During inspection, set `target` to the detected product variant. Send it before installed settings. |
| `ready` | During inspection, replace the ready message with `text`. Optional `settings.resolution` selects the default resolution for the selected target. |
| `step` | `text` describes the current work. The progress bar becomes indeterminate. |
| `progress` | `value` is measured progress for the current step, from 0 to 100. The next step restores the busy indicator. |
| `count` | `value` counts units processed in the current step. An optional positive `total` sets the progress bar and displays both counts. |
| `overall` | `value` is the number of completed stages out of `total` for the operation. This updates a separate progress bar. |
| `installed` | An optional `path` is the installed launcher. To offer Configure and Remove, enable `reconfigure` and send a nonempty `settings` object. Its `options` and `choices` objects supply checkbox and dropdown values by `backendId` if set, or by `id`. Its `resolution` supplies the display resolution. Optional `text` overrides the message during inspection. |
| `handoff` | Complete the operation, show the next steps in `text`, and offer to open the local folder at `path`. Offer Export textures if enabled. |
| `removed` | Removal succeeded. Returning to the start runs a fresh inspection. |
| `recovered` | The previous installation was restored. On successful exit, setup runs a fresh inspection. |
| `textures-transferred` | The archive operation succeeded. |
| `retry-resource` | `text` describes a recoverable download failure. A line containing `retry` on stdin retries the resource in the current operation. EOF requests a pause. |
| `error` | `text` describes the problem. An optional `field` identifies a path the user can correct. |
| `stopped` | Installation paused and may be retried. |

## Pause and completion

Set `interactive` to pass `-interactive=true` to install, configure and
archive transfers. The backend can treat EOF on stdin as a pause request,
including when the window closes. Set `allowPause` to false to hide the
Pause button. Save resumable work before publishing the final installation.
On a clean pause, emit `stopped` and exit zero. For a successful `install`
or `configure`, emit `installed` when components remain installed or
`removed` when configuration removes the last component. The backend can
emit `handoff` when the product needs to be transferred, or `recovered`
after restoring a previous installation. A successful `remove` emits
`removed`. A successful `import-textures` or `export-textures` emits
`textures-transferred`. Exit zero after a completion event. On failure,
emit `error` and exit nonzero. During `inspect`, emit `installed` if the
product is already installed.
