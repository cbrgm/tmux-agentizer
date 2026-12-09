#!/usr/bin/env bash
# Regenerates docs/demo.png: a made-up scene on a private tmux server, the
# real picker on top of it, and its screen rendered to an image.
#
# Needs tmux, fzf, git, python3 with Pillow, and tmux-agentizer on PATH.
# render.py looks for its fonts in macOS locations.
set -euo pipefail

here="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
out="$here/../../docs/demo.png"
work="$(mktemp -d)"
socket="agentizer-demo-$$"
cols=132
rows=40

t() { tmux -L "$socket" "$@"; }
trap 't kill-server 2>/dev/null || true; rm -rf "$work"' EXIT

# The picker previews the bottom of a pane, so the text is pushed down first.
pad() {
	for _ in $(seq 1 44); do echo; done
	cat "$here/panes/$1.txt"
}

repo() { # name branch
	mkdir -p "$work/$1"
	git -C "$work/$1" init -q -b "$2"
}

pane() { # session repo text -> pane id
	pad "$3" >"$work/$3.pad"
	if t has-session -t "=$1" 2>/dev/null; then
		t new-window -d -P -F '#{pane_id}' -t "=$1:" -c "$work/$2" "cat '$work/$3.pad'; exec cat"
	else
		t new-session -d -x "$cols" -y "$rows" -P -F '#{pane_id}' -s "$1" -c "$work/$2" "cat '$work/$3.pad'; exec cat"
	fi
}

mark() { # pane agent state age-in-seconds subject [reason]
	t set-option -p -t "$1" @agentizer-agent "$2"
	t set-option -p -t "$1" @agentizer-state "$3"
	t set-option -p -t "$1" @agentizer-since "$(($(date +%s) - $4))"
	t set-option -p -t "$1" @agentizer-subject "$5"
	if [ -n "${6:-}" ]; then t set-option -p -t "$1" @agentizer-reason "$6"; fi
}

note() { # pane option value
	t set-option -p -t "$1" "@agentizer-$2" "$3"
}

repo acme/webshop feature/coupons
repo acme/billing-api main
repo oss/gopodder fix/empty-enclosure
repo me/dotfiles main

t -f /dev/null new-session -d -x "$cols" -y "$rows" -s zz-boot cat
t set-option -g base-index 1
t set-option -g pane-base-index 1

mark "$(pane acme/webshop acme/webshop blocked)" claude blocked 130 "add coupon codes to the checkout" "Bash: npm test -- checkout"
mark "$(pane acme/webshop acme/webshop w1)" codex working 42 "write tests for the cart reducer"
migrating="$(pane acme/billing-api acme/billing-api w2)"
mark "$migrating" claude working 380 "migrate the invoices table to bigint ids"
note "$migrating" mode bypass
finished="$(pane oss/gopodder oss/gopodder "done")"
mark "$finished" claude "done" 740 "fix the feed parser for empty enclosures"
note "$finished" result "Fixed. Empty enclosure tags are skipped now and a test covers it."
mark "$(pane me/dotfiles me/dotfiles idle)" opencode idle 4000 "tidy the tmux config"

picker="$(t new-session -d -x "$cols" -y "$rows" -P -F '#{pane_id}' -s zz-picker "tmux-agentizer pick; sleep 1")"
sleep 3.5
t send-keys -t "$picker" Down
sleep 0.6
t capture-pane -e -p -t "$picker" >"$work/picker.ansi"

python3 "$here/render.py" "$work/picker.ansi" "$out" "$cols"
