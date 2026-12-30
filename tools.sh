#!/usr/bin/env bash
# Install checksummed client tools into this repository only, on Linux x86-64.
set -euo pipefail
cd "$(dirname "$0")"
[[ $(uname -sm) == "Linux x86_64" ]] || { echo 'Use upstream builds for your architecture.'; exit 1; }
umask 077
mkdir -p .tools
tmp=$(mktemp -d)
trap 'rm -rf -- "$tmp"' EXIT
fetch() {
  curl --proto '=https' --proto-redir '=https' -fsSL --retry 3 --max-time 180 "$1" -o "$tmp/bundle"
  printf '%s  %s\n' "$2" "$tmp/bundle" | sha256sum --check -
}
fetch https://github.com/kubernetes-sigs/kind/releases/download/v0.33.0/kind-linux-amd64 \
 aee6151561422756b764a4ae28e7f44cda5af5a9eead3cc9985112b1de8d8e0d
install -m 755 "$tmp/bundle" .tools/kind
fetch https://dl.k8s.io/release/v1.35.8/bin/linux/amd64/kubectl \
 874d5e72dbb819f43cff16bcd1e4f8bac5b7f2361fe1e55049b0a6c676fb0cbf
install -m 755 "$tmp/bundle" .tools/kubectl
fetch https://github.com/kyverno/kyverno/releases/download/v1.20.0/kyverno-cli_v1.20.0_linux_x86_64.tar.gz \
 06b8f3ca7b5626473be8fb4d343ad54ab84e317142766f72420e7d44b80942e2
tar -xzf "$tmp/bundle" -C .tools kyverno
.tools/kind version
.tools/kubectl version --client
.tools/kyverno version
