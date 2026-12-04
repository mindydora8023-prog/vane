#!/usr/bin/env bash
#
# Stage the rule data an Android build ships, and prove it is the data that was pinned.
#
# The phone cannot fetch its own rules: the first launch may have no network, and the
# hosts that serve meta-rules-dat are exactly the ones a user behind the GFW cannot reach.
# So the rule sets travel inside the APK, and this script is what puts them there.
#
# What it will not do: ship the engine. resources/manifest.json pins mihomo.exe for the
# Windows build, and a 60 MB Windows executable inside an APK would be dead weight that
# also looks, to a scanner, like a bundled binary nobody reviewed. Entries whose kind is
# "engine" are dropped here, and the caller can assert on that.
#
# Every file is checked against the manifest's SHA-256. A mismatch aborts instead of
# producing an APK whose rules are subtly not the ones that were tested.
set -euo pipefail

script_dir="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
repo_root="$(cd "$script_dir/.." && pwd)"

manifest="$repo_root/resources/manifest.json"
out_dir="$repo_root/android/app/src/main/assets/vane"
local_resources=""

usage() {
    cat <<'USAGE'
usage: fetch-android-assets.sh [options]

  --manifest <path>          manifest to read (default: resources/manifest.json)
  --out <dir>                output directory (default: android/app/src/main/assets/vane)
  --local-resources <dir>    copy from a local resources directory instead of downloading
                             (looks in <dir>/geo, <dir>/rules, then <dir> itself)
  -h, --help                 this text
USAGE
}

while [ "$#" -gt 0 ]; do
    case "$1" in
        --manifest)
            [ "$#" -ge 2 ] || { echo "error: --manifest needs a path" >&2; exit 2; }
            manifest="$2"
            shift 2
            ;;
        --out)
            [ "$#" -ge 2 ] || { echo "error: --out needs a path" >&2; exit 2; }
            out_dir="$2"
            shift 2
            ;;
        --local-resources)
            [ "$#" -ge 2 ] || { echo "error: --local-resources needs a path" >&2; exit 2; }
            local_resources="$2"
            shift 2
            ;;
        -h|--help)
            usage
            exit 0
            ;;
        *)
            echo "error: unknown argument: $1" >&2
            usage >&2
            exit 2
            ;;
    esac
done

if [ ! -f "$manifest" ]; then
    echo "error: no manifest at $manifest" >&2
    exit 1
fi

# The interpreter is resolved once. GitHub's runner has python3 and a Windows checkout
# usually has only `python`; both are the same program, and requiring one spelling would
# make the script untestable on the machine it is developed on.
if command -v python3 >/dev/null 2>&1; then
    PYTHON=python3
elif command -v python >/dev/null 2>&1; then
    PYTHON=python
else
    echo "error: python 3 is required to read the manifest" >&2
    exit 1
fi

if [ -n "$local_resources" ] && [ ! -d "$local_resources" ]; then
    echo "error: no directory at $local_resources" >&2
    exit 1
fi

# A fresh tree each run: a stale rule set left behind by an earlier manifest would be
# silently packaged, and the digest written below would not cover it.
rm -rf "$out_dir"
mkdir -p "$out_dir/geo" "$out_dir/rules"

# The plan the download and the digest share. python3 prints one tab-separated record per
# file that belongs in the APK: source URL, destination-relative path, SHA-256.
plan="$(
    "$PYTHON" - "$manifest" <<'PY'
import json
import sys

path = sys.argv[1]
with open(path, "rb") as handle:
    manifest = json.load(handle)

for entry in manifest.get("files", []):
    name = entry.get("name", "")
    kind = entry.get("kind", "")
    source = entry.get("source", "")
    sha = entry.get("sha256", "")

    # The engine is a Windows executable pinned for the desktop build. It has no place in
    # an APK, and this is the only filter that guarantees it cannot slip in.
    if kind == "engine" or name.lower().endswith((".exe", ".zip", ".7z")):
        continue

    if not name or not sha or not source:
        sys.stderr.write("error: manifest entry %r is incomplete\n" % (name,))
        sys.exit(1)

    if name.endswith(".metadb"):
        relative = "geo/" + name
    elif name.endswith(".mrs"):
        relative = "rules/" + name
    else:
        # Not a rule set. Skipping is right: an unknown kind is a manifest this script has
        # not been taught about, and guessing where it belongs is how the engine directory
        # ends up with a file it cannot read.
        continue

    print("%s\t%s\t%s" % (source, relative, sha))
PY
)"

if [ -z "$plan" ]; then
    echo "error: the manifest names no rule data to bundle" >&2
    exit 1
fi

count=0
while IFS=$'\t' read -r source relative expected; do
    [ -n "$source" ] || continue
    dst="$out_dir/$relative"
    mkdir -p "$(dirname "$dst")"

    if [ -n "$local_resources" ]; then
        # Offline path, used by local verification: the same file layout the download
        # produces, read from a directory that already has it.
        base="$(basename "$relative")"
        src=""
        for candidate in \
            "$local_resources/$(dirname "$relative")/$base" \
            "$local_resources/$base"; do
            if [ -f "$candidate" ]; then
                src="$candidate"
                break
            fi
        done
        if [ -z "$src" ]; then
            echo "error: $relative is not in $local_resources" >&2
            exit 1
        fi
        cp "$src" "$dst"
    else
        echo "fetching $relative"
        if ! curl -fsSL --retry 3 --retry-delay 2 --connect-timeout 20 -o "$dst" "$source"; then
            echo "error: could not download $source" >&2
            exit 1
        fi
    fi

    actual="$(
        "$PYTHON" - "$dst" <<'PY'
import hashlib
import sys

digest = hashlib.sha256()
with open(sys.argv[1], "rb") as handle:
    for chunk in iter(lambda: handle.read(1 << 20), b""):
        digest.update(chunk)
# No trailing newline: the value is compared as a string, and on Windows a bare print
# would append \r\n, which is a mismatch that looks like a corrupt download.
sys.stdout.write(digest.hexdigest())
PY
    )"
    # Strip a carriage return a Windows Python could still produce, so the comparison is
    # about the digest and nothing else.
    actual="${actual%$'\r'}"
    if [ "$actual" != "$(printf '%s' "$expected" | tr 'A-F' 'a-f' | tr -d '\r')" ]; then
        echo "error: $relative does not match the manifest" >&2
        echo "  expected $expected" >&2
        echo "  actual   $actual" >&2
        exit 1
    fi
    count=$((count + 1))
done <<< "$plan"

if [ "$count" -eq 0 ]; then
    echo "error: nothing was staged" >&2
    exit 1
fi

# The bundle manifest is what the app reads at launch: it names the files by their path
# inside the asset tree, and its digest covers every one of them, so a half-copied bundle
# is detected on the phone rather than by a rule that mysteriously does not match.
"$PYTHON" - "$manifest" "$out_dir" <<'PY'
import hashlib
import json
import os
import sys

manifest_path, out_dir = sys.argv[1], sys.argv[2]
with open(manifest_path, "rb") as handle:
    source = json.load(handle)

files = []
for entry in source.get("files", []):
    name = entry.get("name", "")
    kind = entry.get("kind", "")
    if kind == "engine" or name.lower().endswith((".exe", ".zip", ".7z")):
        continue
    if name.endswith(".metadb"):
        relative = "geo/" + name
    elif name.endswith(".mrs"):
        relative = "rules/" + name
    else:
        continue

    path = os.path.join(out_dir, relative)
    digest = hashlib.sha256()
    with open(path, "rb") as handle:
        for chunk in iter(lambda: handle.read(1 << 20), b""):
            digest.update(chunk)
    files.append({
        "name": name,
        "path": relative,
        "kind": kind,
        "size": os.path.getsize(path),
        "sha256": digest.hexdigest(),
    })

files.sort(key=lambda item: item["path"])
bundle = hashlib.sha256()
for item in files:
    bundle.update(("%s:%s\n" % (item["path"], item["sha256"])).encode("utf-8"))

out = {
    "mihomoVersion": source.get("mihomoVersion", ""),
    "generatedAt": source.get("generatedAt", ""),
    "bundleSha256": bundle.hexdigest(),
    "files": files,
}
with open(os.path.join(out_dir, "manifest.json"), "w", encoding="utf-8", newline="\n") as handle:
    json.dump(out, handle, indent=2, ensure_ascii=False)
    handle.write("\n")
print("bundle %s: %d files" % (out["bundleSha256"], len(files)))
PY

echo "staged $count files into $out_dir"
