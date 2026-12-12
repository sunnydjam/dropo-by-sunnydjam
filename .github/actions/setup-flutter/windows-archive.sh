# Sourced only for the vendored action. Git Bash on Windows runners no
# longer ships unzip. Accept exactly the archive and arguments setup.sh uses.
if [[ "${RUNNER_OS:-}" == Windows ]]; then
  unzip() {
    [[ $# == 5 && "$1" == -q && "$2" == -o && "$4" == -d ]] || return 2
    local file="$3" dest="$5"
    [[ "${file##*/}" == flutter_windows_3.50.3-stable.zip ]] || return 2
    local digest
    digest=$(sha256sum < "$file") || return 1
    [[ "$digest" == 83e0f5179acbef95a2f01db609753820296834fb7b4e15907a425726fb9963b3* ]] || {
      echo 'Unexpected Flutter SDK digest' >&2
      return 1
    }
    "$SYSTEMROOT/System32/tar.exe" -xf "$file" -C "$dest"
  }
fi
