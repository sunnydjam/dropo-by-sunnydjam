#!/usr/bin/env bash
set -euo pipefail

if [[ $# -ne 1 ]]; then
  printf 'Usage: %s <output-directory>\n' "$0" >&2
  exit 2
fi

output_dir="$(mkdir -p -- "$1" && cd -- "$1" && pwd -P)"
repo_root="$(cd -- "$(dirname -- "$0")/.." && pwd -P)"
frameworks="$repo_root/flutter_app/apple/Frameworks"
mkdir -p -- "$frameworks"
pwsh -NoProfile -File "$repo_root/tools/build-apple-core.ps1" \
  -OutputPath "$frameworks/DropoAppleCore.xcframework"

temp_dir="$(mktemp -d -t dropo-apple-unsigned)"
package_dir=""
cleanup() {
  rm -rf -- "$temp_dir"
  if [[ -n "$package_dir" ]]; then
    rm -rf -- "$package_dir"
  fi
}
trap cleanup EXIT
unsigned_config="$temp_dir/Unsigned.xcconfig"
printf 'CODE_SIGNING_ALLOWED = NO\nCODE_SIGNING_REQUIRED = NO\n' > "$unsigned_config"

cd -- "$repo_root/flutter_app"
flutter pub get --enforce-lockfile
version="$(awk '/^version: / { print $2; exit }' pubspec.yaml)"
release_args=(
  --release
  --no-pub
  "--dart-define=DROPO_APP_VERSION=${version%%+*}"
  "--dart-define=DROPO_ACCOUNT_ENDPOINT=${DROPO_ACCOUNT_ENDPOINT-https://api.droponevedimka.ru}"
)

XCODE_XCCONFIG_FILE="$unsigned_config" flutter build macos "${release_args[@]}"
XCODE_XCCONFIG_FILE="$unsigned_config" flutter build ipa --no-codesign "${release_args[@]}"

macos_app=build/macos/Build/Products/Release/DropoVPN.app
ios_archive=build/ios/archive/Runner.xcarchive
provider_id=in.droponevedimka.dropo.PacketTunnel
test -x "$macos_app/Contents/Library/SystemExtensions/$provider_id.systemextension/Contents/MacOS/$provider_id"
test -x "$ios_archive/Products/Applications/Runner.app/PlugIns/PacketTunnel.appex/PacketTunnel"

macos_asset=DropoVPN-macOS-Unsigned.zip
ios_asset=DropoVPN-iOS-Device-Unsigned.xcarchive.zip
package_dir="$(mktemp -d "$output_dir/.dropo-packages.XXXXXX")"
ditto -c -k --keepParent "$macos_app" "$package_dir/$macos_asset"
ditto -c -k --keepParent "$ios_archive" "$package_dir/$ios_asset"

cd -- "$package_dir"
shasum -a 256 "$macos_asset" "$ios_asset" > SHA256SUMS.txt
shasum -a 256 -c SHA256SUMS.txt
mv -- "$macos_asset" "$ios_asset" SHA256SUMS.txt "$output_dir/"
