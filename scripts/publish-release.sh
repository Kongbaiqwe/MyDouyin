#!/bin/bash
set -euo pipefail

repo=$(cd "$(dirname "$0")/.." && pwd)
dry_run=0
if [[ ${1:-} == --dry-run ]]; then
  dry_run=1
  shift
fi
if [[ $# != 1 || ${1:-} == --help ]]; then
  echo 'Usage: scripts/publish-release.sh [--dry-run] RELEASE_DIR'
  echo 'Verify all three targets and upload to an existing GitHub draft for v<version>.'
  exit 2
fi

release_dir=$(cd "$1" && pwd)
commit=$(cat "$release_dir/SOURCE_COMMIT")
[[ $commit =~ ^[0-9a-f]{40}$ ]] || { echo 'Invalid SOURCE_COMMIT' >&2; exit 1; }
scratch=$(mktemp -d)
trap 'rm -rf "$scratch"' EXIT
git -C "$repo" show "$commit:mygo.json" > "$scratch/mygo.json"
go run "$repo/scripts/verify-release.go" "$scratch/mygo.json" "$release_dir" > "$scratch/assets"
{
  read -r destination
  read -r tag
  assets=()
  manifests=()
  while IFS= read -r asset; do
    case $asset in
      */update-*.json) manifests+=("$asset") ;;
      *) assets+=("$asset") ;;
    esac
  done
} < "$scratch/assets"
checksum=(shasum -a 256)
if command -v sha256sum >/dev/null; then checksum=(sha256sum); fi
for asset in "${assets[@]}" "${manifests[@]}"; do
  (cd "$(dirname "$asset")" && "${checksum[@]}" "$(basename "$asset")")
done > "$scratch/SHA256SUMS"
printf '%s\n' "GitHub draft: $destination $tag ($commit)" "${assets[@]}" SHA256SUMS "${manifests[@]}"
[[ $dry_run == 0 ]] || exit 0

github_repo="github.com/$destination"
[[ $(gh release view "$tag" --repo "$github_repo" --json isDraft --jq .isDraft) == true ]] || {
  echo 'An existing draft is required.' >&2
  exit 1
}
remote_commit=$(gh api --hostname github.com "repos/$destination/commits/$tag" --jq .sha)
[[ $remote_commit == "$commit" ]] || { echo 'GitHub tag does not match SOURCE_COMMIT.' >&2; exit 1; }
gh release upload "$tag" --repo "$github_repo" "${assets[@]}" "$scratch/SHA256SUMS"
gh release upload "$tag" --repo "$github_repo" "${manifests[@]}"
