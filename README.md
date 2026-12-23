# IG2 Resolution Tool

Industry Giant 2 uses legacy Direct3D 7, whose Windows runtime can reject render surfaces wider or taller than 2048 pixels. This prevents the game from starting at resolutions such as 2560×1440, even when the display and GPU support them.

This Windows GUI tool lets you set the game's resolution and refresh rate in `ig2_options.cfg`. It can also download and install the 32-bit **DxWrapper** files and enable DxWrapper's `DdrawResolutionHack`, which removes that legacy Direct3D resolution limit. Optionally mark the config read-only after patching so the game does not replace the chosen settings when it exits.

The resolution-limit workaround is provided by the [DxWrapper](https://github.com/elishacloud/dxwrapper) project; this tool configures it for Industry Giant 2.
