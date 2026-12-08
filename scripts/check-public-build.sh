#!/usr/bin/env bash
# Public build check (make check-public): deletes the host-app-mode-only files listed in build/witems-files.txt
# from a temporary copy, then checks that the standalone app passes web typecheck, lint, test and build
# and go vet and go build (no tags). The repository itself is not touched. The copy lives under mktemp
# (removed at the end) and links web/node_modules from the original.
set -euo pipefail

root=$(cd "$(dirname "$0")/.." && pwd)
list="$root/build/witems-files.txt"
if [ ! -d "$root/web/node_modules" ]; then
	echo "check-public: web/node_modules is missing — run first: cd web && npm ci" >&2
	exit 1
fi

base=${TMPDIR:-/tmp}
tmp=$(mktemp -d "${base%/}/chiron-public.XXXXXX")
trap 'rm -rf "$tmp"' EXIT
echo "check-public: copy $tmp"
rsync -a --exclude .git --exclude node_modules --exclude /dist "$root/" "$tmp/"

removed=0
while IFS= read -r line || [ -n "$line" ]; do
	line=${line%%#*}
	line=$(printf '%s' "$line" | sed -e 's/^[[:space:]]*//' -e 's/[[:space:]]*$//')
	[ -z "$line" ] && continue
	case $line in
	npm-script:*)
		name=$(printf '%s' "${line#npm-script:}" | sed -e 's/^[[:space:]]*//')
		node -e '
			const fs = require("fs"); const [file, name] = process.argv.slice(1);
			const pkg = JSON.parse(fs.readFileSync(file, "utf8"));
			if (!pkg.scripts || !(name in pkg.scripts)) { console.error(`check-public: package.json has no script ${name} (the list is stale)`); process.exit(1); }
			delete pkg.scripts[name];
			fs.writeFileSync(file, JSON.stringify(pkg, null, 2) + "\n");
		' "$tmp/web/package.json" "$name"
		echo "  - web/package.json scripts.$name"
		;;
	*/\*\*)
		dir=${line%/\*\*}
		if [ ! -d "$tmp/$dir" ]; then
			echo "check-public: no directory matches $line (the list is stale)" >&2
			exit 1
		fi
		rm -rf "${tmp:?}/$dir"
		echo "  - $dir/"
		;;
	*)
		matched=0
		for f in "$tmp"/$line; do
			[ -e "$f" ] || continue
			rm -rf "$f"
			matched=1
			echo "  - ${f#"$tmp"/}"
		done
		if [ "$matched" = 0 ]; then
			echo "check-public: no file matches $line (the list is stale)" >&2
			exit 1
		fi
		;;
	esac
	removed=$((removed + 1))
done <"$list"
echo "check-public: removed $removed list entries"

# typecheck would catch standalone code importing a removed file, but look for it first so the reason is plain.
if grep -rnE "from ['\"](@/src/witems|(\.\./)+witems)/" "$tmp/web/src"; then
	echo "check-public: standalone code imports src/witems" >&2
	exit 1
fi

ln -s "$root/web/node_modules" "$tmp/web/node_modules"
(
	cd "$tmp/web"
	npm run typecheck
	npm run lint
	npm test
	npm run build
)
(
	cd "$tmp"
	go vet ./...
	go build -o "$tmp/chiron" ./cmd/chiron
)
echo "check-public: passed — the standalone app builds, typechecks, lints and tests without the host-app-mode-only files"
