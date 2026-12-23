# IG2 Resolution Tool

Industry Giant 2 uses legacy Direct3D 7, whose Windows runtime can reject render surfaces wider or taller than 2048 pixels. This prevents the game from starting at resolutions such as 2560×1440, even when the display and GPU support them.

This Windows GUI tool lets you set the game's resolution and refresh rate in `ig2_options.cfg`. It can also download and install the 32-bit **DxWrapper** files and enable DxWrapper's `DdrawResolutionHack`, which removes that legacy Direct3D resolution limit. Optionally mark the config read-only after patching so the game does not replace the chosen settings when it exits.

The resolution-limit workaround is provided by the [DxWrapper](https://github.com/elishacloud/dxwrapper) project; this tool configures it for Industry Giant 2.

## Usage

1. Download `ig2-resolution-tool.exe` from the repository's **Actions** build artifact and place it in the Industry Giant 2 game directory.
2. Run it, enter the desired width, height, and refresh rate, then click **Patch resolution settings**.
3. If the game still fails at the selected resolution, click **Download and install DxWrapper** to enable the Direct3D 7 resolution hack, then try again.
4. Optionally check **Make config readonly** to prevent the game from reverting the resolution when it exits.

The GitHub Actions workflow builds a Windows x64 GUI executable and publishes it as an artifact for each push, pull request, or manual run.
