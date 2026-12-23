#!/usr/bin/env bash
# Builds the Vulkan layer into target/layer, and a stripped copy into layer/dist for Divvy to
# embed (`test` also runs its unit tests). The Vulkan headers are a pinned download, so the
# build needs no Vulkan SDK.
set -euo pipefail
cd "$(dirname "$0")/.."

# Renovate updates the tag and its commit together; the archive is the commit's.
headers_tag=vulkan-sdk-1.4.370.0
headers_commit=ca4ece43971296ea761ab4d80425b2bdc142db71
out=target/layer
headers=target/vulkan-headers/$headers_tag-${headers_commit:0:12}

if [[ ! -f $headers/include/vulkan/vk_layer.h ]]; then
  rm -rf "$headers" "$headers.tmp"
  mkdir -p "$headers.tmp"
  curl -fsSL --retry 3 "https://github.com/KhronosGroup/Vulkan-Headers/archive/$headers_commit.tar.gz" |
    tar -xz -C "$headers.tmp" --strip-components=1
  mv "$headers.tmp" "$headers"
fi

mkdir -p "$out"
cflags=(-std=c11 -O2 -g -Wall -Wextra -Werror -fPIC -fvisibility=hidden -I"$headers/include")
read -ra wayland <<<"$(pkg-config --cflags --libs wayland-client)"
${CC:-cc} "${cflags[@]}" -shared -Wl,-z,defs -o "$out/libdivvy_layer.so" \
  layer/divvy_layer.c layer/watch.c layer/keys.c layer/scroll.c "${wayland[@]}" -lpthread -ldl
cp layer/divvy_layer.json "$out/"
mkdir -p layer/dist
${STRIP:-strip} --strip-debug -o layer/dist/libdivvy_layer.so "$out/libdivvy_layer.so"
cp layer/divvy_layer.json layer/dist/

if [[ ${1:-} == test ]]; then
  ${CC:-cc} "${cflags[@]}" -fsanitize=address,undefined -o "$out/keys_test" layer/keys_test.c layer/keys.c
  ${CC:-cc} "${cflags[@]}" -fsanitize=address,undefined -o "$out/scroll_test" layer/scroll_test.c layer/scroll.c
  ${CC:-cc} "${cflags[@]}" -fsanitize=address,undefined -o "$out/watch_test" \
    layer/watch_test.c layer/keys.c layer/scroll.c "${wayland[@]}" -lpthread -ldl
  "$out/keys_test"
  "$out/scroll_test"
  "$out/watch_test"
fi
