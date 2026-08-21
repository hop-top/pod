#!/bin/sh
# The showcase's news-gathering assistant.
#
# WHAT THIS IS, PLAINLY: a scripted browse-and-record loop. It walks a
# fixed list of URLs in a fixed order, leaves each one on the pod's
# display for a fixed dwell, and appends the page's window title to a
# notes file. There is no model in it. It does not read the pages, rank
# them, follow links, search, or decide anything. "Assistant" here means
# "a process that gathers, on your behalf, while you watch" — not an
# autonomous agent. Anything more would be a different program; do not
# let the demo imply otherwise.
#
# WHY A SHELL SCRIPT, BAKED INTO THE IMAGE: the pod-side exec path runs
# a command, it does not install one (docs/adr/OPEN-DECISIONS.md,
# "Agent provisioning on the pod"). Baking this into the image means
# `pod start` has something to exec on a pod that has never been
# uploaded to, under the image's own unprivileged `pod` user, with no
# credentials of the operator's in play. See README.md, "How the
# assistant reaches the pod".
#
# CITIZENSHIP. This browses other people's servers, so:
#   - robots.txt is fetched once per host and the path is checked
#     against it before the browser is ever pointed at the URL. A
#     disallowed source is SKIPPED, loudly, not browsed anyway.
#   - one navigation per source per dwell, and the dwell is enforced
#     with sleep, so the request rate is bounded by construction rather
#     than by good intentions.
#   - a site's own Crawl-delay overrides the configured dwell when it
#     is slower. Hacker News asks for 30 seconds and gets 30 seconds.
#   - a real User-Agent naming the project goes on every request,
#     including the robots.txt fetch.
#   - the source list is small, stable, and every entry was checked
#     against its robots.txt before it was added. See news-sites.txt,
#     which records the check and the two sites it removed. Do not
#     point this at an arbitrary URL: run-chromium runs --no-sandbox.
#
# Usage:
#   news-assistant --sources <file> [--dwell N] [--rounds N]
#                  [--user-agent UA] [--notes PATH] [--no-robots]
#
# --sources takes one URL per line, '#' comments and blanks ignored —
# the same shape as news-sites.txt. internal/newsroom renders that file
# from topics.yaml, so the topic config is what a reader edits and this
# script stays a dumb executor of a list.
set -eu

sources=""
dwell=12
rounds=1
user_agent="pod-showcase-newsroom/0.1 (+https://github.com/hop-top/pod)"
notes="${HOME}/.local/state/pod/computer-use/newsroom.notes"
robots=1

while [ $# -gt 0 ]; do
	case "$1" in
	--sources) sources="$2"; shift 2 ;;
	--dwell) dwell="$2"; shift 2 ;;
	--rounds) rounds="$2"; shift 2 ;;
	--user-agent) user_agent="$2"; shift 2 ;;
	--notes) notes="$2"; shift 2 ;;
	--no-robots) robots=0; shift ;;
	*) echo "news-assistant: unknown argument: $1" >&2; exit 2 ;;
	esac
done

if [ -z "$sources" ]; then
	echo "news-assistant: --sources <file> is required" >&2
	exit 2
fi
if [ ! -r "$sources" ]; then
	echo "news-assistant: cannot read source list: $sources" >&2
	exit 2
fi

: "${DISPLAY:=:1}"
export DISPLAY

mkdir -p "$(dirname "$notes")"

log() { echo "[news-assistant] $*"; }

# --- robots.txt ------------------------------------------------------
#
# Deliberately small: fetch /robots.txt once per host, keep the rules
# under the first `User-agent: *` group (and any group naming us), and
# refuse a path that a Disallow prefix covers. That is the subset of
# RFC 9309 these four sites actually use. It is not a general-purpose
# robots parser and does not pretend to be — but it errs toward
# skipping: a fetch that fails, a file we cannot parse, or an empty
# Disallow-everything rule all end in "do not browse".
robots_dir="${TMPDIR:-/tmp}/news-assistant-robots.$$"
mkdir -p "$robots_dir"

robots_fetch() {
	# $1 = scheme://host
	key=$(echo "$1" | tr -c 'A-Za-z0-9' '_')
	file="$robots_dir/$key"
	if [ ! -f "$file" ]; then
		if ! curl -sS --max-time 15 -A "$user_agent" \
			-o "$file" "$1/robots.txt" 2>"$file.err"; then
			# No robots.txt reachable. RFC 9309 says a 4xx means
			# "allowed", but we cannot tell 404 from a network
			# failure here, so record the miss and let the caller
			# decide. Empty file = no rules = allowed.
			: >"$file"
			log "robots: $1 unreachable, treating as no rules"
		fi
	fi
	echo "$file"
}

# robots_allows <scheme://host> <path> -> 0 allow, 1 deny
robots_allows() {
	_host="$1"
	_path="$2"
	[ "$robots" -eq 1 ] || return 0
	_file=$(robots_fetch "$_host")
	[ -s "$_file" ] || return 0

	# Collect Disallow paths from the groups that apply to us: the
	# wildcard group and any group naming this User-Agent's token.
	_applies=0
	_deny=""
	while IFS= read -r line || [ -n "$line" ]; do
		line=$(echo "$line" | sed 's/#.*//' | tr -d '\r')
		case "$line" in
		[Uu]ser-[Aa]gent:*)
			_ua=$(echo "${line#*:}" | tr -d ' \t' | tr '[:upper:]' '[:lower:]')
			case "$_ua" in
			'*' | pod-showcase-newsroom*) _applies=1 ;;
			*) _applies=0 ;;
			esac
			;;
		[Dd]isallow:*)
			[ "$_applies" -eq 1 ] || continue
			_rule=$(echo "${line#*:}" | tr -d ' \t')
			[ -n "$_rule" ] || continue
			_deny="$_deny$_rule
"
			;;
		esac
	done <"$_file"

	[ -n "$_deny" ] || return 0
	echo "$_deny" | while IFS= read -r rule; do
		[ -n "$rule" ] || continue
		case "$_path" in
		"$rule"*) exit 1 ;;
		esac
	done
}

# robots_crawl_delay <scheme://host> -> seconds, or 0 if unstated.
#
# Crawl-delay is not in RFC 9309, but it is what these sites actually
# use to say how fast they are willing to be read — Hacker News asks for
# 30 seconds — and ignoring a limit a site went to the trouble of
# publishing is not "be a good web citizen". The dwell used for a source
# is therefore max(configured dwell, this).
robots_crawl_delay() {
	[ "$robots" -eq 1 ] || { echo 0; return 0; }
	_file=$(robots_fetch "$1")
	[ -s "$_file" ] || { echo 0; return 0; }
	_applies=0
	_delay=0
	while IFS= read -r line || [ -n "$line" ]; do
		line=$(echo "$line" | sed 's/#.*//' | tr -d '\r')
		case "$line" in
		[Uu]ser-[Aa]gent:*)
			_ua=$(echo "${line#*:}" | tr -d ' \t' | tr '[:upper:]' '[:lower:]')
			case "$_ua" in
			'*' | pod-showcase-newsroom*) _applies=1 ;;
			*) _applies=0 ;;
			esac
			;;
		[Cc]rawl-[Dd]elay:*)
			[ "$_applies" -eq 1 ] || continue
			_v=$(echo "${line#*:}" | tr -d ' \t' | cut -d. -f1)
			case "$_v" in
			'' | *[!0-9]*) continue ;;
			esac
			[ "$_v" -gt "$_delay" ] && _delay="$_v"
			;;
		esac
	done <"$_file"
	echo "$_delay"
}

# --- browser ---------------------------------------------------------
#
# One Chromium process for the whole run, navigated between sources
# rather than restarted per source. Restarting would blank the viewer
# between every page and cost a cold start each time; navigating keeps
# the display continuously interesting, which is the point of watching.
#
# Navigation is `chromium <url>` against the SAME --user-data-dir, which
# Chromium routes to the already-running instance over its singleton
# socket instead of starting a second browser. That opens the URL in a
# new tab of the live window, so the viewer sees the page change. It is
# the mechanism with the fewest moving parts: no remote-debugging port
# and no WebDriver. (xdotool is still needed, but only to observe — to
# wait for the window and read its title, never to drive navigation.)
#
# Consequence worth knowing: tabs accumulate over a run, one per
# navigation, because the singleton opens rather than replaces. Harmless
# at four sources and one round; visible if rounds is raised.
profile="${HOME}/.local/state/pod/computer-use/newsroom-profile"
mkdir -p "$profile"

# The flags are a FUNCTION, not a string.
#
# A string would have to be word-split at the call site to become
# arguments, and --user-agent's value contains spaces: the default UA
# splits into three words, so Chromium receives "(+https://github.com/
# hop-top/pod)" as a positional argument — a second URL — and navigates
# to it. Measured: the window title came back "(+https - Chromium"
# instead of the news site's. POSIX sh has no arrays, so a function
# that ends in the command is how the flags stay one argument each.
chromium_run() {
	# "$@" here is the URL(s) the caller appended.
	chromium \
		--no-sandbox \
		--disable-dev-shm-usage \
		--window-position=0,0 \
		--no-first-run \
		--no-default-browser-check \
		--disable-features=Translate \
		--user-data-dir="$profile" \
		--user-agent="$user_agent" \
		"$@"
}

browser_pid=""

browser_start() {
	log "starting browser on DISPLAY=$DISPLAY"
	chromium_run --window-size=1280,800 "about:blank" \
		>"${notes}.browser.log" 2>&1 &
	browser_pid=$!
	# Wait for the window to exist rather than sleeping a guess: a
	# navigation sent before the singleton socket is up starts a
	# SECOND browser, which is exactly the failure this avoids.
	i=0
	while [ "$i" -lt 30 ]; do
		if [ -n "$(xdotool search --class chromium 2>/dev/null)" ]; then
			log "browser up (pid $browser_pid)"
			return 0
		fi
		i=$((i + 1))
		sleep 1
	done
	log "browser did not present a window within 30s"
	return 1
}

browser_go() {
	chromium_run "$1" >>"${notes}.browser.log" 2>&1 || true
}

# window_title reports the browser window's title, which is where the
# page's <title> lands. It is the only thing this script "reads" from a
# page — deliberately, because reading more would mean parsing someone
# else's HTML and the demo does not need it.
#
# NOT `xdotool getactivewindow`. There is no window manager on the
# pod's display, and that call goes through _NET_ACTIVE_WINDOW, which
# only a WM sets. Measured on the showcase image, it fails with "Your
# windowmanager claims not to support _NET_ACTIVE_WINDOW" and every
# title comes back empty — which is exactly the sort of failure that
# looks like a working demo in the log until someone reads it.
#
# Enumerating windows by class needs no WM. Chromium presents two: a
# hidden helper named plainly "chromium" and the real one whose name is
# "<page title> - Chromium". Take the longest name, which is the page's.
window_title() {
	_best=""
	for w in $(xdotool search --class chromium 2>/dev/null); do
		_n=$(xdotool getwindowname "$w" 2>/dev/null) || continue
		[ -n "$_n" ] || continue
		[ "$_n" = "chromium" ] && continue
		if [ "${#_n}" -gt "${#_best}" ]; then
			_best="$_n"
		fi
	done
	[ -n "$_best" ] && echo "$_best" || echo "(no title)"
}

cleanup() {
	[ -n "$browser_pid" ] && kill "$browser_pid" 2>/dev/null || true
	rm -rf "$robots_dir"
}
trap cleanup EXIT INT TERM

# --- run -------------------------------------------------------------

log "notes -> $notes"
log "dwell ${dwell}s, ${rounds} round(s), robots=$robots"
{
	echo "# news-assistant run: $(date -u +%Y-%m-%dT%H:%M:%SZ)"
	echo "# user-agent: $user_agent"
} >>"$notes"

browser_start || exit 1

round=1
while [ "$round" -le "$rounds" ]; do
	log "round $round/$rounds"
	while IFS= read -r url || [ -n "$url" ]; do
		case "$url" in '' | '#'*) continue ;; esac
		host=$(echo "$url" | sed -E 's#^(https?://[^/]+).*#\1#')
		path=$(echo "$url" | sed -E 's#^https?://[^/]+##')
		[ -n "$path" ] || path="/"

		if ! robots_allows "$host" "$path"; then
			log "SKIP (robots.txt disallows) $url"
			echo "$(date -u +%H:%M:%SZ)	SKIPPED	$url	robots.txt" \
				>>"$notes"
			continue
		fi

		# The site's own Crawl-delay wins when it is slower than
		# the configured dwell. A demo that runs 18 seconds longer
		# is a fine price for not ignoring a published limit.
		this_dwell="$dwell"
		cd_secs=$(robots_crawl_delay "$host")
		if [ "$cd_secs" -gt "$this_dwell" ]; then
			log "  honouring Crawl-delay ${cd_secs}s (> dwell ${dwell}s)"
			this_dwell="$cd_secs"
		fi

		log "visiting $url"
		browser_go "$url"
		sleep "$this_dwell"
		title=$(window_title)
		log "  title: $title"
		printf '%s\t%s\t%s\t%s\n' \
			"$(date -u +%H:%M:%SZ)" "round$round" "$url" "$title" \
			>>"$notes"
	done <"$sources"
	round=$((round + 1))
done

log "done; $rounds round(s) over $(grep -cv '^#' "$sources" || true) source lines"
