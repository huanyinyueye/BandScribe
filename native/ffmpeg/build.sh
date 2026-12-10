#!/usr/bin/env bash
# Cross-builds the small static ffmpeg.exe BandScribe ships: MP3/WAV/FLAC in, WAV/MP3 out,
# and the audio filters the practice export uses (amix, asetrate, aresample, atempo, alimiter).
# Same FFmpeg commit as the FFmpeg-Builds archive it replaces. Needs mingw-w64, make and git
# (Ubuntu: apt install mingw-w64 make git); nasm is fetched with apt-get download, no root needed.
#   bash native/ffmpeg/build.sh <work-dir> <out-dir>
set -euo pipefail
work=${1:?work dir}
out=${2:?out dir}
ffmpeg_commit=8524289d26289716f667e3386378a02c69272332
lame_url=https://downloads.sourceforge.net/project/lame/lame/3.100/lame-3.100.tar.gz
lame_sha256=ddfe36cab873794038ae2c1210557ad34857a4b6bdc515785d1da9e175b1da1e
jobs=$(nproc)
mkdir -p "$work" "$out"
work=$(cd "$work" && pwd)
out=$(cd "$out" && pwd)
prefix=$work/prefix
cross=x86_64-w64-mingw32

if ! command -v nasm >/dev/null; then
    if [ ! -x "$work/nasm/usr/bin/nasm" ]; then
        (cd "$work" && apt-get download nasm && dpkg -x nasm_*.deb nasm)
    fi
    export PATH=$work/nasm/usr/bin:$PATH
fi

if [ ! -f "$prefix/lib/libmp3lame.a" ]; then
    curl -fsSL --retry 3 -o "$work/lame.tar.gz" "$lame_url"
    echo "$lame_sha256  $work/lame.tar.gz" | sha256sum -c -
    rm -rf "$work/lame-3.100" && tar -xzf "$work/lame.tar.gz" -C "$work"
    (cd "$work/lame-3.100" &&
        ./configure --host=$cross --prefix="$prefix" --enable-static --disable-shared \
            --disable-frontend --disable-decoder --enable-nasm &&
        make -j"$jobs" && make install)
fi

if [ ! -d "$work/ffmpeg/.git" ]; then
    git init -q "$work/ffmpeg"
    git -C "$work/ffmpeg" remote add origin https://github.com/FFmpeg/FFmpeg.git
fi
if [ "$(git -C "$work/ffmpeg" rev-parse -q --verify HEAD || true)" != "$ffmpeg_commit" ]; then
    git -C "$work/ffmpeg" fetch -q --depth 1 origin "$ffmpeg_commit"
    git -C "$work/ffmpeg" checkout -q --force --detach "$ffmpeg_commit"
fi

cd "$work/ffmpeg"
make distclean >/dev/null 2>&1 || true
./configure --prefix="$prefix" --cross-prefix=$cross- --arch=x86_64 --target-os=mingw32 \
    --pkg-config=false --extra-cflags="-I$prefix/include" --extra-ldflags="-L$prefix/lib -static" \
    --enable-static --disable-shared --disable-debug --disable-doc --disable-network \
    --disable-autodetect --disable-everything --disable-ffplay --disable-ffprobe \
    --disable-avdevice --disable-swscale --enable-w32threads \
    --enable-libmp3lame \
    --enable-protocol=file,pipe \
    --enable-demuxer=mp3,wav,flac,aiff,w64 \
    --enable-muxer=wav,mp3,w64 \
    --enable-parser=mpegaudio,flac \
    --enable-decoder=mp3,mp3float,mp1,mp1float,mp2,mp2float,flac,pcm_s16le,pcm_s24le,pcm_s32le,pcm_f32le,pcm_f64le,pcm_u8,pcm_s16be,pcm_s24be,pcm_s32be,pcm_f32be \
    --enable-encoder=libmp3lame,pcm_s16le,pcm_s24le,pcm_s32le,pcm_f32le \
    --enable-filter=abuffer,abuffersink,aformat,anull,aresample,amix,asetrate,atempo,alimiter,anullsrc,volume,apad,atrim,asplit,amerge,pan,channelmap \
    --extra-version=bandscribe
make -j"$jobs"
${cross}-strip -o "$out/ffmpeg.exe" ffmpeg.exe
cp LICENSE.md COPYING.LGPLv2.1 "$out/"
cp "$work/lame-3.100/COPYING" "$out/lame-COPYING"
git rev-parse HEAD > "$out/ffmpeg-commit.txt"
