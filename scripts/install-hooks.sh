#!/usr/bin/env bash
# Installs a git pre-commit hook that runs gitleaks on staged changes and
# checks Go formatting. Use pre-commit (see .pre-commit-config.yaml) instead
# if you already have it installed.
set -euo pipefail
root="$(git rev-parse --show-toplevel)"
hook="$root/.git/hooks/pre-commit"
cat > "$hook" <<'HOOK'
#!/usr/bin/env bash
set -euo pipefail
command -v gitleaks >/dev/null || { echo "gitleaks not installed: go install github.com/zricethezav/gitleaks/v8@v8.28.0"; exit 1; }
gitleaks git --pre-commit --staged --no-banner --redact .
files=$(git diff --cached --name-only --diff-filter=ACM -- '*.go')
if [ -n "$files" ]; then
  bad=$(gofmt -l $files)
  [ -z "$bad" ] || { echo "gofmt needed: $bad"; exit 1; }
fi
HOOK
chmod +x "$hook"
echo "installed $hook"
