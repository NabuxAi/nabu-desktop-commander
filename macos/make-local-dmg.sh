#!/bin/bash
# Build without installing any extra tools. Use the illustrated layout when available.
set -euo pipefail
app=$1
dmg=$2
python=$3
here=$(cd "$(dirname "$0")" && pwd)
[[ -d "$app" && ! -e "$dmg" && ! -L "$dmg" ]] || exit 1
/usr/bin/codesign --verify --strict --deep "$app"
work=$(mktemp -d)
trap 'rm -rf -- "$work"' EXIT
if "$python" -c 'import dmgbuild, PIL' >/dev/null 2>&1 &&
   "$python" "$here/installer.py" "$app" "$work/illustrated.dmg" &&
   /usr/bin/hdiutil verify "$work/illustrated.dmg"; then
    mv "$work/illustrated.dmg" "$dmg"
else
    folder="$work/installer"
    mkdir "$folder"
    /usr/bin/ditto "$app" "$folder/Nabu Desktop Commander.app"
    ln -s /Applications "$folder/Applications"
    printf '%s\n' 'Drag Nabu Desktop Commander to Applications. Open it from Applications before granting access.' > "$folder/1 - Drag Nabu to Applications.txt"
    /usr/bin/hdiutil create -quiet -volname "Drag Nabu to Applications" -format UDZO -fs HFS+ -srcfolder "$folder" "$dmg"
    /usr/bin/hdiutil verify "$dmg"
fi
