#!/usr/bin/env bash
set -euo pipefail
cd "$(dirname "$0")/.."
root=$PWD
mkdir -p build bundle
engine=fcdf11ce393741db1bf7a84c9d3b6d74c6684866 # transcribe.cpp 0.6.0
ffmpeg=9.1
model=cohere-transcribe-2.0-nano-Q8_0.gguf
repo=https://huggingface.co/handy-computer/cohere-transcribe-2.0-nano-gguf
jobs=${JOBS:-$(sysctl -n hw.ncpu 2>/dev/null || getconf _NPROCESSORS_ONLN || echo 4)}
native=build/native
cmake_args=(-DCMAKE_BUILD_TYPE=Release)
if [[ $(uname -s) == Darwin ]]; then
    # Metal uses Apple's Objective-C headers. Keep Clang separate from any
    # existing CMake cache configured with Homebrew GCC.
    SDKROOT=$(xcrun --sdk macosx --show-sdk-path)
    export SDKROOT
    CC=$(xcrun --find clang)
    CXX=$(xcrun --find clang++)
    export CC CXX ASM="$CC" OBJC="$CC" OBJCXX="$CXX"
    export MACOSX_DEPLOYMENT_TARGET=15.0
    cmake_args+=("-DCMAKE_OSX_DEPLOYMENT_TARGET=$MACOSX_DEPLOYMENT_TARGET")
    native=build/native-appleclang
fi

fetch() {
    if [[ ! -s "$2" ]]; then
        curl --fail --location --retry 3 --continue-at - --output "$2.part" "$1"
        mv "$2.part" "$2"
    fi
}
verify() {
    printf '%s  %s\n' "$1" "$2" | shasum -a 256 -c -
}

# Git LFS object ID of the Q8_0 weights used by Cleanr.
hash=2afb16bce03e75f2c25aefc3dbc0eaba8734a98a6ddb3bba50147d6b6fcbcd89
fetch "$repo/resolve/main/$model" "bundle/$model"
verify "$hash" "bundle/$model"
[[ $(wc -c < "bundle/$model") -eq 527797280 ]] || { echo "Unexpected Q8_0 model size" >&2; exit 1; }

src="$root/build/transcribe.cpp-$engine"
fetch "https://github.com/handy-computer/transcribe.cpp/archive/$engine.tar.gz" "build/$engine.tar.gz"
verify 2549f11a50447b95db742844b0c1f7c9eb4a9fa9408aa23ff800e34aa7a1a8a2 "build/$engine.tar.gz"
if [[ ! -f "$src/include/transcribe.h" ]]; then
    tar -xzf "build/$engine.tar.gz" -C build
fi
cmake -S native -B "$native" -DENGINE_SOURCE="$src" "${cmake_args[@]}"
cmake --build "$native" --target recognize --parallel "$jobs"
cp "$native/recognize" bundle/recognize

archive="build/ffmpeg-$ffmpeg.tar.xz"
fetch "https://ffmpeg.org/releases/ffmpeg-$ffmpeg.tar.xz" "$archive"
verify 1a4d394ae63d190a526cd052eb4415c156b5c5e2df37efab41a7de0b8fde2433 "$archive"
if [[ ! -f "build/ffmpeg-$ffmpeg/configure" ]]; then
    tar -xf "$archive" -C build
fi
(
    cd "build/ffmpeg-$ffmpeg"
    if [[ ! -f ffbuild/config.mak || "$root/scripts/bundle.sh" -nt ffbuild/config.mak ]]; then
        ./configure --cc="${CC:-cc}" --cxx="${CXX:-c++}" --disable-autodetect --disable-shared --enable-static --disable-doc \
          --disable-debug --disable-ffplay --disable-network --disable-avdevice \
          --disable-encoders --enable-encoder=pcm_f32le --enable-zlib
    fi
    make -j"$jobs" ffmpeg ffprobe
    cp ffmpeg ffprobe "$root/bundle/"
)
if [[ $(uname -s) == Darwin ]]; then
    for tool in bundle/{ffmpeg,ffprobe,recognize}; do
        if otool -L "$tool" | tail -n +2 | grep -Ev '^[[:space:]]+(/usr/lib/|/System/Library/)'; then
            echo "Unexpected non-system library in $tool" >&2
            exit 1
        fi
        codesign --force --sign - "$tool"
    done
fi
{
    echo "Cohere Transcribe 2 Nano by Cohere Labs, Q8_0 conversion by Handy Computer."
    echo "$repo (SHA-256 $hash)"
    cat "$src/scripts/lib/phonon-LICENSE-Apache-2.0.txt"
    echo
    echo "transcribe.cpp $engine"
    cat "$src/LICENSE" "$src/THIRD-PARTY-LICENSES.md"
    echo
    echo "FFmpeg $ffmpeg, https://ffmpeg.org/. Unmodified LGPL build."
    cat "build/ffmpeg-$ffmpeg/COPYING.LGPLv2.1"
} > bundle/NOTICES.txt
