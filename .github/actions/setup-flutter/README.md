# Pinned Flutter setup action

This is the existing MIT-licensed `subosito/flutter-action` from
[commit 1a449444c387b1966244ae4d4f8c696479add0b2](https://github.com/subosito/flutter-action/tree/1a449444c387b1966244ae4d4f8c696479add0b2).
Its `setup.sh` and `LICENSE` are retained verbatim. The only changes to
`action.yaml` replace its two `actions/cache@v5` references with the complete
[actions/cache commit 55cc8345863c7cc4c66a329aec7e433d2d1c52a9](https://github.com/actions/cache/commit/55cc8345863c7cc4c66a329aec7e433d2d1c52a9).
The nested cache steps use upstream release `v6.1.0`.

The repository requires full SHA pins for all Actions, including nested
composite steps. Pinning only the upstream Flutter action was insufficient:
GitHub rejected its floating cache references before tests or packaging began.
Using this checked-in copy keeps that requirement enabled without changing
Flutter 3.50.1, the SDK/pub cache keys, installation script or workflow inputs.
Both callers check out the repository before invoking the local action.

`provenance.json` records the upstream revision, original file SHA-256 values
and the reviewed cache pin. `tools/test_release_workflow_security.py` verifies
those hashes, the narrowly modified manifest and full pins in workflows and
local composite actions. An upstream update must refresh these records and
retain its license; do not copy a floating cache reference back into this file.
