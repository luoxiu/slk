#!/usr/bin/env bash
# Package a release of slk on this machine.
#
#   scripts/agent-release.sh v0.65.0-agent.1
#
# Builds the commit checked out (HEAD) for darwin and linux, arm64 and
# x86_64; packs each binary with README.md and LICENSE into
# slk_<version>_<os>_<arch>.tar.gz; writes checksums.txt and slk.rb, the
# Homebrew formula with those checksums (brew-formula.sh); and prints the
# commands that publish them.
#
# It publishes nothing: no tag is made or pushed and no release created.
#
# darwin builds with cgo (the keychain needs it), so they need a Mac with
# Xcode's command line tools; linux builds without cgo and cross-compiles
# from anywhere.
#
# The darwin binaries are signed with a Developer ID and the hardened
# runtime: only such a build keeps the Slack login in the keychain, and the
# keychain knows the next version by the same signer and identifier. So the
# identifier below must never change, and an unsigned release would find
# itself locked out of the login. SLK_SIGN_IDENTITY picks the certificate.
#
# Output: dist/<tag>/ (dist/ is gitignored).

set -euo pipefail

usage() {
	echo "usage: scripts/agent-release.sh <tag>   e.g. v0.65.0-agent.1" >&2
	exit 2
}

[ $# -eq 1 ] || usage
tag=$1
[[ $tag =~ ^v[0-9]+\.[0-9]+\.[0-9]+(-[0-9A-Za-z.]+)?$ ]] || {
	echo "agent-release: $tag is not a version tag like v0.65.0-agent.1" >&2
	exit 2
}
version=${tag#v}

root=$(git rev-parse --show-toplevel)
cd "$root"

if ! git diff --quiet HEAD --; then
	echo "agent-release: the working tree has uncommitted changes; a release is built from a commit" >&2
	exit 1
fi
commit=$(git rev-parse HEAD)
if git rev-parse -q --verify "refs/tags/$tag" >/dev/null; then
	tagged=$(git rev-parse "$tag^{commit}")
	if [ "$tagged" != "$commit" ]; then
		echo "agent-release: tag $tag is at $tagged, not HEAD ($commit)" >&2
		exit 1
	fi
fi
identity=${SLK_SIGN_IDENTITY:-Developer ID Application}
identifier=com.github.luoxiu.slk
if ! security find-identity -v -p codesigning | grep -qF "$identity"; then
	echo "agent-release: no '$identity' certificate on this Mac, so the darwin binaries cannot be signed" >&2
	exit 1
fi

date=$(date -u +%Y-%m-%dT%H:%M:%SZ)

out="$root/dist/$tag"
rm -rf "$out"
mkdir -p "$out"
stage=$(mktemp -d)
trap 'rm -rf "$stage"' EXIT

ldflags="-s -w -X main.version=$version -X main.commit=$commit -X main.date=$date"

# os arch(go) arch(archive) cgo
targets=(
	"darwin arm64 arm64 1"
	"darwin amd64 x86_64 1"
	"linux arm64 arm64 0"
	"linux amd64 x86_64 0"
)

# The libraries compiled in ask for their licenses to go along.
{
	cat THIRD_PARTY_NOTICES
	scripts/library-licenses.sh
} >"$stage/THIRD_PARTY_NOTICES"

for t in "${targets[@]}"; do
	read -r goos goarch arch cgo <<<"$t"
	name="slk_${version}_${goos}_${arch}"
	echo "building $name"
	dir="$stage/$name"
	mkdir -p "$dir"
	CGO_ENABLED=$cgo GOOS=$goos GOARCH=$goarch \
		go build -trimpath -ldflags "$ldflags" -o "$dir/slk" ./cmd/slk
	if [ "$goos" = darwin ]; then
		codesign --force --sign "$identity" --identifier "$identifier" --options runtime --timestamp "$dir/slk"
		# Developer ID, not a development certificate: slk checks the same.
		codesign --verify --strict -R='anchor apple generic and certificate leaf[field.1.2.840.113635.100.6.1.13] exists' "$dir/slk"
	fi
	cp README.md LICENSE "$stage/THIRD_PARTY_NOTICES" "$dir/"
	chmod 0755 "$dir/slk"
	chmod 0644 "$dir/README.md" "$dir/LICENSE" "$dir/THIRD_PARTY_NOTICES"
	# Flat: everything at the top.
	# COPYFILE_DISABLE keeps macOS's ._ metadata files out.
	COPYFILE_DISABLE=1 tar -czf "$out/$name.tar.gz" -C "$dir" slk README.md LICENSE THIRD_PARTY_NOTICES
done

(cd "$out" && shasum -a 256 ./*.tar.gz | sed 's| \./| |' | sort -k2 >checksums.txt)
scripts/brew-formula.sh "$tag" "$out/checksums.txt" >"$out/slk.rb"

# The binary this machine runs says what it is.
host="slk_${version}_$(go env GOHOSTOS)_$(go env GOHOSTARCH | sed 's/amd64/x86_64/')"
if [ -f "$out/$host.tar.gz" ]; then
	tar -xzf "$out/$host.tar.gz" -C "$stage" slk
	echo
	echo "$host: $("$stage/slk" --version | head -n 1)"
fi

echo
echo "packages in $out:"
(cd "$out" && ls -l)
echo
cat "$out/checksums.txt"

branch_note=""
if [ "$(git rev-parse -q --verify origin/main || true)" != "$commit" ]; then
	branch_note="  # HEAD is not origin/main: release from main"
fi

cat <<EOF

Nothing has been published. Once the tests and the smoke test against the
real Slack (scripts/agent-smoke.sh) pass, ask the owner, then publish with
these (docs/agent-cli/maintaining.md):

  git tag $tag $commit$branch_note
  git push origin $tag
  gh release create $tag --repo luoxiu/slk --verify-tag --title $tag --notes '<one line: what changed>' \\
    $out/*.tar.gz $out/checksums.txt

Then, once the release is up, Homebrew (a checkout of luoxiu/homebrew-tap):

  cp $out/slk.rb ~/dev/luoxiu/homebrew-tap/Formula/slk.rb
  git -C ~/dev/luoxiu/homebrew-tap commit -m 'slk $version' Formula/slk.rb
  git -C ~/dev/luoxiu/homebrew-tap push origin main
EOF
