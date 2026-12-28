#!/usr/bin/env bash
# CI on main and release/**: is this push a merge that brings in code CI has
# already tested? It is when the commit is a merge whose files are exactly
# those of the branch it merged (its second parent: the PR's head, which was
# up to date with the base) and CI's run for the pull request (or a manual run)
# passed on that head. A push to try/** does not count: it builds no debs. Nor
# does a fork's pull request, which can change what CI does. The build job then
# stops after this check and reports success, so the merge costs no second run;
# dev-build.yml builds the debs itself when the run has none.
# Writes same=true or same=false to $GITHUB_OUTPUT. Needs GH_TOKEN with
# actions: read, and the history checked out (both parents).
set -euo pipefail

out() {
  echo "$2"
  echo "same=$1" >>"${GITHUB_OUTPUT:-/dev/stdout}"
  exit 0
}

case "${GITHUB_EVENT_NAME:-}:${GITHUB_REF:-}" in
  push:refs/heads/main | push:refs/heads/release/*) ;;
  *) out false "Not a push to main or a release line: running everything." ;;
esac

head=$(git rev-parse -q --verify 'HEAD^2^{commit}') ||
  out false "Not a merge commit: running everything."
[ "$(git rev-parse 'HEAD^{tree}')" = "$(git rev-parse "$head^{tree}")" ] ||
  out false "The merge differs from the merged branch's head $head (the base had moved): running everything."

passed=$(gh api "repos/$GITHUB_REPOSITORY/actions/workflows/ci.yml/runs?head_sha=$head&status=success&per_page=50" \
  --jq '[.workflow_runs[] | select(.event == "pull_request" or .event == "workflow_dispatch") | select(.head_repository.full_name == env.GITHUB_REPOSITORY) | .html_url] | first // empty') || passed=""
[ -n "$passed" ] ||
  out false "No passed CI run on the merged branch's head $head: running everything."

out true "Same files as $head, which CI passed in $passed: nothing to run again."
