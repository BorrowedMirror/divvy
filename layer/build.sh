#!/usr/bin/env bash
# Builds the Vulkan layer into target/layer, and a stripped copy into layer/dist for Divvy to
# embed (`test` also runs its unit tests). The Vulkan headers are a pinned download, so the
# build needs no Vulkan SDK.
set -euo pipefail
cd "$(dirname "$0")/.."

headers_tag=vulkan-sdk-1.4.363.0
headers_sha256=4a078be12bef21cfebc09d878b77a63cff9d68f899254a0b00d0e37ef73e7f7e
out=target/layer
headers=target/vulkan-headers/$headers_tag

if [[ ! -f $headers/include/vulkan/vk_layer.h ]]; then
  mkdir -p "$headers"
  tarball=$(mktemp)
  trap 'rm -f "$tarball"' EXIT
  curl -fsSL --retry 3 -o "$tarball" \
    "https://github.com/KhronosGroup/Vulkan-Headers/archive/refs/tags/$headers_tag.tar.gz"
  echo "$headers_sha256  $tarball" | sha256sum -c --quiet
  tar -xzf "$tarball" -C "$headers" --strip-components=1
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
  "$out/keys_test"
  "$out/scroll_test"
fi
