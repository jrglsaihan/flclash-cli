#!/bin/sh
set -eu
out=${1:-dist}
mkdir -p "$out"
export CGO_ENABLED=0
for os in darwin windows; do
    ext=""
    if [ "$os" = windows ]; then ext=".exe"; fi
    for arch in arm64 amd64; do
        name=flclash-cli-$os-$arch$ext
        echo "Building $name"
        GOOS=$os GOARCH=$arch go build -mod=readonly -buildvcs=false -trimpath -tags with_gvisor -ldflags '-s -w' -o "$out/$name" .
    done
done
(cd "$out" && shasum -a 256 flclash-cli-darwin-arm64 flclash-cli-darwin-amd64 flclash-cli-windows-arm64.exe flclash-cli-windows-amd64.exe > SHA256SUMS)
