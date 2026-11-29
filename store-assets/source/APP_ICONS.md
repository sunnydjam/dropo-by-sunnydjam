# Application icons

The square transparent cable-heart artwork is `app-icon-master.png`. Run `python tools/prepare-app-icons.py` from the repository root with Pillow installed to export all Windows ICO frames, Android foregrounds and legacy launcher densities. Each platform uses the same full-color heart. Connected has a green dot at bottom center, failed has a red dot, and idle has no dot. The historical filenames `icon_grey` and `icon_green` correspond to idle and connected.

Rebuild the launcher resource with `rsrc -arch amd64 -ico app/assets/icons/app_icon.ico -o launcher/dropo_icon_windows_amd64.syso` (rsrc v0.10.2), then copy that same resource to `app/dropo_icon_windows_amd64.syso` for the background executable.
