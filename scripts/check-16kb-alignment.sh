#!/usr/bin/env bash
#
# Refuse a native library Android 15 cannot load.
#
# Android 15 on a 16 KB page device maps every LOAD segment at a 16 KB boundary. A library
# linked with the old 4 KB assumption either fails to load or, worse, loads and faults on
# the first page-crossing access - which reads as a crash inside the Go runtime, far from
# the linker flag that caused it.
#
# The check is the linker's own promise: every PT_LOAD segment must be aligned to a 16 KB
# multiple, and at least 16 KB. There is no partial pass. One segment at 0x1000 means the
# binary was linked against 4 KB and the phone will not run it.
#
# --parse-readelf-output exists so the parser can be tested on a workstation: the machine
# that reviews this script may not have an arm64 NDK, and a gate that has never been
# proved to fail is not a gate.
set -euo pipefail

target_alignment=0x4000
target_bytes=$((16 * 1024))

usage() {
    cat <<'USAGE'
usage: check-16kb-alignment.sh <path-to.so>
       check-16kb-alignment.sh --parse-readelf-output <file>

  --parse-readelf-output <file>   parse saved `readelf -lW` output instead of a binary
                                  (used to test this script without an arm64 NDK)
  -h, --help                      this text
USAGE
}

if [ "$#" -eq 0 ]; then
    usage >&2
    exit 2
fi

parse_only=""
binary=""
while [ "$#" -gt 0 ]; do
    case "$1" in
        --parse-readelf-output)
            [ "$#" -ge 2 ] || { echo "error: --parse-readelf-output needs a file" >&2; exit 2; }
            parse_only="$2"
            shift 2
            ;;
        -h|--help)
            usage
            exit 0
            ;;
        -*)
            echo "error: unknown argument: $1" >&2
            usage >&2
            exit 2
            ;;
        *)
            binary="$1"
            shift
            ;;
    esac
done

# find_readelf picks the reader to use.
#
# llvm-readelf is preferred over readelf because the NDK ships it and it understands the
# same binary on every host; GNU readelf from an old distribution can print a different
# column layout, which is exactly the kind of difference a gate must not have.
find_readelf() {
    if [ -n "${READELF:-}" ]; then
        printf '%s' "$READELF"
        return 0
    fi
    for root in "${ANDROID_NDK_HOME:-}" "${ANDROID_NDK_ROOT:-}"; do
        [ -n "$root" ] || continue
        for candidate in "$root"/toolchains/llvm/prebuilt/*/bin/llvm-readelf; do
            if [ -x "$candidate" ]; then
                printf '%s' "$candidate"
                return 0
            fi
        done
    done
    if [ -n "${ANDROID_HOME:-}" ]; then
        for candidate in "$ANDROID_HOME"/ndk/*/toolchains/llvm/prebuilt/*/bin/llvm-readelf; do
            if [ -x "$candidate" ]; then
                printf '%s' "$candidate"
                return 0
            fi
        done
    fi
    if command -v llvm-readelf >/dev/null 2>&1; then
        command -v llvm-readelf
        return 0
    fi
    if command -v readelf >/dev/null 2>&1; then
        command -v readelf
        return 0
    fi
    return 1
}

if [ -n "$parse_only" ]; then
    if [ ! -f "$parse_only" ]; then
        echo "error: no such file: $parse_only" >&2
        exit 1
    fi
    listing="$(cat "$parse_only")"
    label="$parse_only"
else
    if [ -z "$binary" ]; then
        usage >&2
        exit 2
    fi
    if [ ! -f "$binary" ]; then
        echo "error: no such library: $binary" >&2
        exit 1
    fi
    reader="$(find_readelf)" || {
        echo "error: no llvm-readelf or readelf found; set READELF=<path>" >&2
        exit 1
    }
    listing="$("$reader" -lW "$binary")"
    label="$binary"
fi

# The interpreter is resolved once: a GitHub runner has python3 and a Windows checkout
# usually has only `python`.
if command -v python3 >/dev/null 2>&1; then
    PYTHON=python3
elif command -v python >/dev/null 2>&1; then
    PYTHON=python
else
    echo "error: python 3 is required to parse the program headers" >&2
    exit 1
fi

# The parse: a LOAD line ends with its alignment, so the last field is the number to read.
# Counting matches as well as failures means a library with no LOAD segments - which is not
# a shared object at all - is refused rather than silently passing an empty check.
parsed="$(
    printf '%s\n' "$listing" | "$PYTHON" -c '
import sys

loads = []
for line in sys.stdin:
    fields = line.split()
    if len(fields) < 2 or fields[0] != "LOAD":
        continue
    align = fields[-1]
    loads.append(align)

for align in loads:
    print(align)
'
)"

if [ -z "$parsed" ]; then
    echo "FAIL: $label has no LOAD segments, so it is not a loadable library" >&2
    exit 1
fi

checked=0
failed=0
index=0
while IFS= read -r align; do
    # A Windows Python prints \r\n, so the value can carry a carriage return that would
    # make arithmetic fail on a line that is otherwise correct.
    align="${align%$'\r'}"
    [ -n "$align" ] || continue
    index=$((index + 1))
    checked=$((checked + 1))

    # The requirement is a 16 KB multiple at least as large as a page: the loader maps the
    # segment at its own alignment, so a larger power of two (0x10000, for instance) is
    # strictly better than 0x4000, while 0x1000 is the 4 KB assumption that fails on a 16 KB
    # device. Testing `% 0x4000 == 0` rather than `== 0x4000` is what keeps a good library
    # from being refused for being aligned more generously than the minimum.
    value=$((align))
    if [ "$value" -ge "$target_bytes" ] && [ $((value % target_bytes)) -eq 0 ]; then
        echo "  LOAD #$index alignment $align: ok"
    else
        echo "  LOAD #$index alignment $align: FAIL (want a multiple of $target_alignment)" >&2
        failed=$((failed + 1))
    fi
done <<< "$parsed"

if [ "$checked" -eq 0 ]; then
    echo "FAIL: $label has no LOAD segment alignments to check" >&2
    exit 1
fi

if [ "$failed" -ne 0 ]; then
    echo "FAIL: $label has $failed of $checked LOAD segment(s) not aligned to a $target_alignment multiple" >&2
    echo "  relink with -Wl,-z,max-page-size=16384 -Wl,-z,common-page-size=16384" >&2
    exit 1
fi

echo "PASS: $label, all $checked LOAD segment(s) aligned to a $target_alignment multiple"
