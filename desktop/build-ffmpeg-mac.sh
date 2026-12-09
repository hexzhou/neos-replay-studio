#!/bin/bash
set -euo pipefail
# Requires Xcode Command Line Tools and pkg-config (brew install pkgconf).
task_root="$(cd "$(dirname "$0")" && pwd)"
task_build="$task_root/vendor/source-build"
task_dest="$task_root/vendor/darwin-arm64"
mkdir -p "$task_build" "$task_dest"
cd "$task_build"
download() {
  local url="$1" name="$2" digest="$3"
  if ! [ -f "$name" ]; then curl --fail --location --retry 2 --max-time 180 "$url" -o "$name"; fi
  echo "$digest  $name" | shasum -a 256 -c -
}
download https://ffmpeg.org/releases/ffmpeg-8.0.1.tar.xz ffmpeg.tar.xz 05ee0b03119b45c0bdb4df654b96802e909e0a752f72e4fe3794f487229e5a41
download https://code.videolan.org/videolan/x264/-/archive/b35605ace3ddf7c1a5d67a2eb553f034aef41d55/x264-b35605ace3ddf7c1a5d67a2eb553f034aef41d55.tar.gz x264.tar.gz cd71a7515b0e9a012e1ac9b1f8415bebcaf6fc97d4db32286642ac4c0fbe24f9
mkdir -p x264 ffmpeg-src
tar -xf x264.tar.gz -C x264 --strip-components=1
tar -xf ffmpeg.tar.xz -C ffmpeg-src --strip-components=1
export MACOSX_DEPLOYMENT_TARGET=13.0
cd x264
./configure --enable-static --disable-cli --disable-opencl --prefix="$task_build/prefix"
make -j8
make install
cd ../ffmpeg-src
export PKG_CONFIG_PATH="$task_build/prefix/lib/pkgconfig"
./configure --disable-everything --disable-autodetect --disable-doc --disable-debug \
  --disable-ffplay --enable-ffmpeg --disable-ffprobe --enable-static --disable-shared \
  --enable-gpl --enable-libx264 --enable-videotoolbox --enable-audiotoolbox --enable-zlib \
  --enable-encoder=libx264,h264_videotoolbox,aac,pcm_s16le \
  --enable-decoder=mjpeg,png,h264,aac,pcm_s16le,wrapped_avframe \
  --enable-parser=h264,mjpeg,png,aac --enable-demuxer=image2pipe,mov,wav \
  --enable-muxer=mp4,mov,null,wav --enable-protocol=file,pipe \
  --enable-filter=scale,format,color,null,anull,aresample --enable-indev=lavfi \
  --pkg-config-flags=--static
make -j8
cp ffmpeg "$task_dest/ffmpeg.new"
mv "$task_dest/ffmpeg.new" "$task_dest/ffmpeg"
cp COPYING.GPLv2 "$task_dest/LICENSE"
cp ../x264/COPYING "$task_dest/x264-LICENSE"
cp "$task_build/ffmpeg.tar.xz" "$task_build/x264.tar.gz" "$task_dest/"
cp "$task_root/build-ffmpeg-mac.sh" "$task_dest/build-source.sh"
echo neos-ffmpeg-8.0.1-v2 > "$task_dest/version.txt"
