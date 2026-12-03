#!/usr/bin/env bash
set -euo pipefail

if [[ $# -ne 2 ]]; then
  printf 'Usage: %s <output-directory> <preview-version>\n' "$0" >&2
  exit 2
fi

output_dir="$(mkdir -p -- "$1" && cd -- "$1" && pwd -P)"
repo_root="$(cd -- "$(dirname -- "$0")/.." && pwd -P)"
source_commit="$(git -C "$repo_root" rev-parse --verify HEAD)"
frameworks="$repo_root/flutter_app/apple/Frameworks"
mkdir -p -- "$frameworks"
pwsh -NoProfile -File "$repo_root/tools/build-apple-core.ps1" \
  -OutputPath "$frameworks/DropoAppleCore.xcframework"

# The preview runs the Flutter UI with a simulated connection.
preview_args=(
  --release
  --no-pub
  --dart-define=BRIDGE=mock
  "--dart-define=DROPO_APP_VERSION=$2"
  "--dart-define=DROPO_BUILD_HASH=$source_commit"
)

cd -- "$repo_root/flutter_app"
flutter pub get --enforce-lockfile
flutter build macos "${preview_args[@]}"
flutter build ipa --no-codesign "${preview_args[@]}"

macos_asset=DropoVPN-macOS-preview.zip
ios_asset=DropoVPN-iOS-Device-Unsigned.xcarchive.zip
ditto -c -k --keepParent build/macos/Build/Products/Release/DropoVPN.app "$output_dir/$macos_asset"
ditto -c -k --keepParent build/ios/archive/Runner.xcarchive "$output_dir/$ios_asset"

cd -- "$output_dir"
shasum -a 256 "$macos_asset" "$ios_asset" > SHA256SUMS.txt
shasum -a 256 -c SHA256SUMS.txt
