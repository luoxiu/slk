#!/usr/bin/env bash
# Read-only smoke test of a new slk build against real Slack: runs the
# read commands with the installed slk and with the new binary, and
# compares what they print.
#
#   scripts/agent-smoke.sh <new-binary> [<old-binary>]
#
# <old-binary> defaults to the slk on PATH (the one mise installed).
# SLK_SAFE_MODE=1 is forced, so no write command can run; the commands
# below only read anyway. `channel mark` and `draft create` are left out:
# the first changes read state, the second is allowed in safe mode.
#
# Each command runs with the old binary, then at once with the new one;
# both outputs are sorted with `jq -S` and compared:
#   same          byte for byte the same
#   same fields   same field paths, some values differ (new messages,
#                 counts that moved between the two runs)
#   fields differ a field path only one side has; the paths are listed
# `listen` runs both binaries side by side for 25 seconds and compares,
# per event type, the field paths of the lines each one printed; a type
# only one side printed is a failure unless it is a single event (the two
# listeners start and stop a moment apart).
#
# Channel, ts and user ids come from `channel list` and `message list`
# on this workspace, never from this file. SLK_WORKSPACE picks the
# workspace when more than one is signed in.
#
# Exit 0: every comparison is same or same fields. 1: a field differs, a
# command failed on one side, or printed no JSON. 2: usage. 3: Slack is not
# signed in on this machine, nothing compared.
#
# Outputs stay in the directory printed at the end.

set -euo pipefail

usage() {
	echo "usage: scripts/agent-smoke.sh <new-binary> [<old-binary>]" >&2
	exit 2
}

[ $# -ge 1 ] && [ $# -le 2 ] || usage
new=$1
old=${2:-$(command -v slk || true)}
[ -x "$new" ] || { echo "agent-smoke: $new is not an executable" >&2; exit 2; }
[ -n "$old" ] && [ -x "$old" ] || { echo "agent-smoke: no installed slk on PATH; pass the old binary" >&2; exit 2; }
command -v jq >/dev/null || { echo "agent-smoke: needs jq" >&2; exit 2; }

export SLK_SAFE_MODE=1

out=$(mktemp -d "${TMPDIR:-/tmp}/slk-smoke.XXXXXX")
mkdir -p "$out/old" "$out/new"
report="$out/report.txt"
: >"$report"
failed=0
listen_seconds=25

echo "old: $old ($("$old" --version 2>/dev/null | head -n 1))"
echo "new: $new ($("$new" --version 2>/dev/null | head -n 1))"
echo "out: $out"
echo

# A JSON document's field paths, array indexes folded to [], one per line.
field_paths() {
	jq -r '[paths | map(if type == "number" then "[]" else tostring end) | join(".")] | unique | .[]' "$1"
}

line() {
	printf '%-50s %s\n' "$1" "$2" | tee -a "$report"
}

detail() {
	printf '    %s\n' "$1" | tee -a "$report"
}

# list_paths <label> <file>: the first 20 lines of a path list, indented.
list_paths() {
	local n
	n=$(wc -l <"$2" | tr -d ' ')
	[ "$n" -gt 0 ] || return 0
	detail "$1 ($n):"
	head -n 20 "$2" | while IFS= read -r p; do detail "  $p"; done
	[ "$n" -le 20 ] || detail "  ..."
}

# compare <label> <name>: compare old/<name>.json with new/<name>.json.
compare() {
	local label=$1 name=$2
	local a="$out/old/$name.json" b="$out/new/$name.json"
	local ca cb
	ca=$(cat "$out/old/$name.exit") cb=$(cat "$out/new/$name.exit")
	# A command the new build added: the old one rejects it as unknown.
	# That is the change itself, not a regression.
	if [ "$ca" != 0 ] && [ "$cb" = 0 ] && grep -q 'unknown command' "$out/old/$name.err"; then
		line "$label" "only the new one has this command"
		return
	fi
	if [ "$ca" != 0 ] || [ "$cb" != 0 ]; then
		line "$label" "failed (exit code old=${ca} new=${cb})"
		[ "$ca" = 0 ] || detail "old: $(head -c 300 "$out/old/$name.err")"
		[ "$cb" = 0 ] || detail "new: $(head -c 300 "$out/new/$name.err")"
		failed=1
		return
	fi
	if ! jq -e . "$a" >/dev/null 2>&1 || ! jq -e . "$b" >/dev/null 2>&1; then
		line "$label" "not JSON"
		failed=1
		return
	fi
	jq -S . "$a" >"$a.sorted"
	jq -S . "$b" >"$b.sorted"
	if cmp -s "$a.sorted" "$b.sorted"; then
		line "$label" "same"
		return
	fi
	field_paths "$a" >"$a.paths"
	field_paths "$b" >"$b.paths"
	comm -23 "$a.paths" "$b.paths" >"$out/old/$name.only"
	comm -13 "$a.paths" "$b.paths" >"$out/new/$name.only"
	if [ ! -s "$out/old/$name.only" ] && [ ! -s "$out/new/$name.only" ]; then
		line "$label" "same fields"
		return
	fi
	line "$label" "fields differ"
	list_paths "only in the old one" "$out/old/$name.only"
	list_paths "only in the new one" "$out/new/$name.only"
	failed=1
}

# run_one <old|new> <name> <args...>
run_one() {
	local side=$1 name=$2 bin
	shift 2
	if [ "$side" = old ]; then bin=$old; else bin=$new; fi
	set +e
	"$bin" "$@" >"$out/$side/$name.json" 2>"$out/$side/$name.err"
	printf '%s' "$?" >"$out/$side/$name.exit"
	set -e
}

# check <label> <name> <args...>: run both, then compare.
check() {
	local label=$1 name=$2
	shift 2
	printf '%s\n' "$*" >"$out/$name.cmd"
	run_one old "$name" "$@"
	run_one new "$name" "$@"
	compare "$label" "$name"
}

# Signed in? exit 2 is the agent commands' "not signed in".
run_one new auth "auth" "test"
if [ "$(cat "$out/new/auth.exit")" = 2 ]; then
	echo "agent-smoke: Slack is not signed in on this machine ($(head -c 200 "$out/new/auth.err"))." >&2
	echo "agent-smoke: Nothing was checked. Run this on the machine where slk is signed in; do not --add-workspace for it." >&2
	exit 3
fi

check "auth test" auth auth test

# Pick a conversation with messages from people, preferring one with a
# thread, out of the first page of `channel list`. The new binary picks;
# both binaries then read the same ids.
check "channel list --limit 999" channels channel list --limit 999
jq -e . "$out/new/channels.json" >/dev/null 2>&1 || {
	echo "agent-smoke: channel list printed no JSON; cannot pick a channel" >&2
	exit 1
}
next=$(jq -r '.next_cursor // ""' "$out/new/channels.json")
if [ -n "$next" ]; then
	check "channel list --limit 999 --cursor" channels2 channel list --limit 999 --cursor "$next"
fi

channel="" ts="" user="" root=""
for id in $(jq -r '.channels[] | select(.is_im | not) | .id' "$out/new/channels.json" | head -n 15); do
	probe="$out/probe-$id.json"
	"$new" message list "$id" --limit 25 --max-body-chars 1 >"$probe" 2>/dev/null || continue
	u=$(jq -r '[.messages[] | select(.author.user_id // "" | length > 0)][0].author.user_id // ""' "$probe")
	[ -n "$u" ] || continue
	r=$(jq -r '[.messages[] | select((.reply_count // 0) > 0)][0].ts // ""' "$probe")
	if [ -z "$channel" ] || { [ -z "$root" ] && [ -n "$r" ]; }; then
		channel=$id user=$u root=$r
		ts=$(jq -r '[.messages[] | select(.author.user_id // "" | length > 0)][0].ts' "$probe")
	fi
	[ -n "$root" ] && break
done
if [ -z "$channel" ]; then
	echo "agent-smoke: none of the first 15 conversations in channel list has a message from a person" >&2
	failed=1
else
	printf 'channel %s, ts %s, user %s, thread root %s\n\n' "$channel" "$ts" "$user" "${root:-(none)}" | tee -a "$report"
	check "message list --max-body-chars -1 --resolve-users" history \
		message list "$channel" --max-body-chars -1 --resolve-users
	if [ -n "$root" ]; then
		check "message list --thread-ts" thread \
			message list "$channel" --thread-ts "$root" --max-body-chars -1 --resolve-users
	fi
	check "message list --include-reactions ... 400" reactions \
		message list "$channel" --include-reactions --resolve-users --max-body-chars 400
	check "channel get" channel channel get "$channel"
	check "message get --ts" get message get "$channel" --ts "$ts"
	check "user get" user user get "$user"
fi

check "unreads --max-messages 3" unreads unreads --max-messages 3
check "thread list --limit 20" threads thread list --limit 20
check "message draft list" drafts message draft list
check "message scheduled list" scheduled message scheduled list
check "later list --limit 5" later later list --limit 5

# listen: both side by side, so they see the same events.
echo
echo "listen: ${listen_seconds}s each, side by side"
"$old" listen >"$out/old/listen.jsonl" 2>"$out/old/listen.err" &
pid_old=$!
"$new" listen >"$out/new/listen.jsonl" 2>"$out/new/listen.err" &
pid_new=$!
sleep "$listen_seconds"
kill "$pid_old" "$pid_new" 2>/dev/null || true
wait "$pid_old" 2>/dev/null || true
wait "$pid_new" 2>/dev/null || true

# Per event type, the field paths across every line of that type.
listen_paths() {
	jq -s -r '
		group_by(.type)[] | .[0].type as $t
		| [.[] | [paths | map(if type == "number" then "[]" else tostring end) | join(".")]] | add | unique[]
		| "\($t)\t\(.)"' "$1"
}

ok_listen=1
for side in old new; do
	if ! jq -e -s 'length > 0' "$out/$side/listen.jsonl" >/dev/null 2>&1; then
		line "listen ($side)" "no output, or not JSON lines"
		detail "$(head -c 300 "$out/$side/listen.err")"
		failed=1 ok_listen=0
	fi
done
if [ "$ok_listen" = 1 ]; then
	listen_paths "$out/old/listen.jsonl" | sort >"$out/old/listen.paths"
	listen_paths "$out/new/listen.jsonl" | sort >"$out/new/listen.paths"
	types=$(cut -f1 "$out/old/listen.paths" "$out/new/listen.paths" | sort -u)
	for t in $types; do
		n_old=$(jq -s --arg t "$t" '[.[] | select(.type == $t)] | length' "$out/old/listen.jsonl")
		n_new=$(jq -s --arg t "$t" '[.[] | select(.type == $t)] | length' "$out/new/listen.jsonl")
		awk -F '\t' -v t="$t" '$1 == t { print $2 }' "$out/old/listen.paths" >"$out/old/listen-$t.paths"
		awk -F '\t' -v t="$t" '$1 == t { print $2 }' "$out/new/listen.paths" >"$out/new/listen-$t.paths"
		label="listen $t (old $n_old, new $n_new)"
		if [ "$n_old" = 0 ] || [ "$n_new" = 0 ]; then
			# One event at the edge of the window is the two listeners
			# starting and stopping a moment apart; more is a binary that
			# stopped (or started) printing that type.
			if [ $((n_old + n_new)) -le 1 ]; then
				line "$label" "one side got 1 event (they start and stop a moment apart; not a failure)"
			else
				line "$label" "only one side got any"
				failed=1
			fi
			continue
		fi
		comm -23 "$out/old/listen-$t.paths" "$out/new/listen-$t.paths" >"$out/old/listen-$t.only"
		comm -13 "$out/old/listen-$t.paths" "$out/new/listen-$t.paths" >"$out/new/listen-$t.only"
		if [ ! -s "$out/old/listen-$t.only" ] && [ ! -s "$out/new/listen-$t.only" ]; then
			line "$label" "same fields"
		else
			line "$label" "fields differ"
			list_paths "only in the old one" "$out/old/listen-$t.only"
			list_paths "only in the new one" "$out/new/listen-$t.only"
			failed=1
		fi
	done
fi

echo
echo "report: $report"
exit "$failed"
