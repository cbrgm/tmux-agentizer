#!/usr/bin/env bash
# Plugin entry point. Finds the tmux-agentizer binary, downloads it from the
# latest release if there is none or the plugin was updated since, then
# registers keys and hooks.
set -u

repo="cbrgm/tmux-agentizer"
name="tmux-agentizer"
dir="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
bin="$dir/bin/$name"

# The checkout the binary was downloaded for. A plugin update moves it, and
# that is when the binary is fetched again: no network on an ordinary start.
rev="$(git -C "$dir" rev-parse HEAD 2>/dev/null || true)"

say() {
	tmux display-message "$name: $1"
}

fail() {
	say "$1"
	exit 1
}

tmp=""
trap '[ -n "$tmp" ] && rm -rf "$tmp"' EXIT

download() {
	local os arch asset url
	os="$(uname -s | tr '[:upper:]' '[:lower:]')"
	case "$(uname -m)" in
	x86_64 | amd64) arch="amd64" ;;
	arm64 | aarch64) arch="arm64" ;;
	armv7l) arch="arm-7" ;;
	armv6l) arch="arm-6" ;;
	i386 | i686) arch="386" ;;
	*)
		say "no prebuilt binary for $(uname -m), install it with go install"
		return 1
		;;
	esac
	asset="${name}_${os}-${arch}"
	url="https://github.com/$repo/releases/latest/download/$asset"

	if ! tmp="$(mktemp -d)"; then
		say "cannot create a temporary directory"
		return 1
	fi
	if ! curl -fsSL -o "$tmp/$asset" "$url" || ! curl -fsSL -o "$tmp/$asset.sha256" "$url.sha256"; then
		say "download of $asset failed"
		return 1
	fi
	(
		cd "$tmp" || exit 1
		if command -v sha256sum >/dev/null 2>&1; then
			sha256sum -c "$asset.sha256"
		else
			shasum -a 256 -c "$asset.sha256"
		fi
	) >/dev/null 2>&1 || {
		say "checksum of $asset does not match, nothing installed"
		return 1
	}

	if ! mkdir -p "$dir/bin" || ! chmod +x "$tmp/$asset" || ! mv "$tmp/$asset" "$bin"; then
		say "cannot install to $dir/bin"
		return 1
	fi
	echo "$rev" >"$dir/bin/.rev"
}

if command -v "$name" >/dev/null 2>&1; then
	bin="$(command -v "$name")"
elif [ -x "${GOBIN:-$HOME/go/bin}/$name" ]; then
	bin="${GOBIN:-$HOME/go/bin}/$name"
elif [ ! -x "$bin" ]; then
	download || exit 1
elif [ -n "$rev" ] && [ "$rev" != "$(cat "$dir/bin/.rev" 2>/dev/null)" ]; then
	# A failed update keeps the binary that is there.
	download || true
fi

"$bin" setup || fail "setup failed"
