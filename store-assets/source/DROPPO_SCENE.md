# DrOppo and the home planet

The current mascot is the Field Diagnostician, with mint skin, amber eyes, brass goggles and an ivory coat. The same four transparent poses appear in the Windows Flutter scene and the Android WebGL scene.

| State | Artwork |
| --- | --- |
| Disconnected | The doctor looks over the gray planet, holding a loose cable and pressing his stethoscope against the curved surface. |
| Connecting | The doctor flies with one fist raised. The orbit uses a separate rear illustration on Android. |
| Error | The doctor floats with a sad expression, a chart and broken cable ends. |
| Connected | The doctor hovers facing the viewer, smiling with his arms folded. |

The four state sprites, five transition poses and two hovering gesture cels are in `flutter_app/assets/mascot`. Flutter blends the sprites around their eye positions. Android embeds the same PNG bytes in `flutter_app/assets/android_home/art.js` to keep the WebView offline. Both renderers clip the entire waiting sprite to the visible radius of the Earth. A separate cable extends from the hand over the surface, sways and occasionally sparks. A small textured mesh animates the ear tips and brows. Reduced motion keeps the cable still and disables sparks and facial movement. During connected motion the figure bobs, the free edge of the cape ripples, and two extra cels provide a blink and a brief adjustment of the goggles. Reduced motion shows a single pose without an orbit. The connection control retains its own hit target and accessibility label.

Generation prompts are in `DROPPO_SCENE_ASSETS.json`. Earth provenance is in `earth-night-globe.provenance.json`.

## Checks before the combined release

Run Flutter analysis and the planet surface/motion, DrOppo home, existing home
layout and space-shell tests. The DrOppo integration tests cover desktop, compact
Windows, Android and a narrow phone with enlarged text. For actual UI renders,
run them with `DROPO_UI_CAPTURE=true` and an external `DROPO_UI_CAPTURE_DIR`.

Source implementation and simulated UI checks do not replace the combined
Windows/Android package, signing and release checks after Boost is complete.

## Verification completed 2026-11-11

- Flutter 3.47.1 / Dart 3.13.1: `flutter analyze --no-pub` passed with no issues.
- `planet_surface_test.dart`, `planet_rotation_test.dart`,
  `droppo_home_test.dart`: 41 tests passed, including generated Flutter renders.
- `home_dashboard_test.dart`, `home_variant_one_test.dart`,
  `space_shell_test.dart`, `ui_feedback_shell_test.dart`,
  `space_background_test.dart`, `vpn_response_test.dart`: 157 tests passed.
- `git diff --check` passed.
- Visually inspected desktop and Android-layout captures, including the narrow
  phone at 1.6 text scale, seated contact with the rim and error notification
  collapse. These are widget-test renders with a mock connection bridge, not
  a new device or network test.
- The three PNGs have genuine alpha and are decoded once at bounded resolution.
  The Earth preserves the source's soft alpha in every color state. The original
  site asset has mostly alpha 252–253, so tests compare alpha byte-for-byte
  instead of incorrectly requiring 255.
- Replacing the old bundled atlas offsets most of the new sprite size: the net
  uncompressed bundled artwork increase is 830,341 bytes.

These checks describe the original visual implementation. The 3.1.7 release
also runs the integrated CI and Windows packaging gates on the final commit;
Android APK and Google Play AAB receive separate artifact verification.
