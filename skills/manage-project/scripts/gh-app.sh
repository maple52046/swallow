#!/usr/bin/env bash
# Run gh (or any command) as a GitHub App installation, keeping secrets out of argv.
set -euo pipefail
# Without this, an API failure inside $(...) would not stop the caller.
shopt -s inherit_errexit

usage() {
  cat <<'EOF'
Usage: gh-app.sh <command> [args...]

Run GitHub CLI calls as a GitHub App installation (a bot identity) instead of a personal login.

Commands:
  gh <gh-args...>       Run gh with an installation token in GH_TOKEN.
  run -- <cmd...>       Run any command with an installation token in GH_TOKEN.
  identity              Print the app and installation (account, repository selection, permissions) as JSON.
                        Never prints a token.
  installations         List the app's installations (id, account) as JSON; use it to find the installation ID.
  refresh               Drop the cached token, for example after the app's permissions changed.
  -h, --help            Show this help.

Configuration (directory: $PM_GH_APP_DIR, default ~/.config/pm-gh-app):
  app.pem               The app's private key, mode 600.
  app.env               GH_APP_ID=<id> and GH_APP_INSTALLATION_ID=<id> (not secrets).

Requires: bash, openssl, curl, python3, gh.

Examples:
  gh-app.sh installations
  gh-app.sh identity
  gh-app.sh gh issue list -R <OWNER>/<REPO>

Exit codes: 0 success; 1 usage error; 2 missing or unsafe configuration; 3 GitHub API error.
EOF
}

die() { local code=$1; shift; printf 'gh-app.sh: %s\n' "$*" >&2; exit "$code"; }

CONF_DIR="${PM_GH_APP_DIR:-$HOME/.config/pm-gh-app}"
KEY="$CONF_DIR/app.pem"
ENV_FILE="$CONF_DIR/app.env"
CACHE_DIR="${XDG_RUNTIME_DIR:-$CONF_DIR/.cache}/pm-gh-app"
API="${PM_GH_API_URL:-https://api.github.com}"

load_config() {
  [[ -f "$KEY" ]] || die 2 "private key not found: $KEY (save the app's private key there with mode 600)"
  [[ "$(stat -c %a "$KEY")" == 600 ]] || die 2 "private key must be mode 600: chmod 600 $KEY"
  [[ -f "$ENV_FILE" ]] || die 2 "config not found: $ENV_FILE (write GH_APP_ID=... and GH_APP_INSTALLATION_ID=...)"
  # shellcheck disable=SC1090
  source "$ENV_FILE"
  [[ -n "${GH_APP_ID:-}" ]] || die 2 "GH_APP_ID is not set in $ENV_FILE"
}

need_installation() {
  [[ -n "${GH_APP_INSTALLATION_ID:-}" ]] || die 2 "GH_APP_INSTALLATION_ID is not set in $ENV_FILE; find it with: gh-app.sh installations"
}

b64url() { openssl base64 -A | tr '+/' '-_' | tr -d '='; }

# iat is backdated 60 s for clock drift; GitHub rejects exp more than 10 minutes ahead.
make_jwt() {
  local now header payload unsigned sig
  now=$(date +%s)
  header=$(printf '{"alg":"RS256","typ":"JWT"}' | b64url)
  payload=$(printf '{"iat":%d,"exp":%d,"iss":"%s"}' $((now - 60)) $((now + 540)) "$GH_APP_ID" | b64url)
  unsigned="$header.$payload"
  sig=$(printf '%s' "$unsigned" | openssl dgst -sha256 -sign "$KEY" -binary | b64url)
  printf '%s.%s' "$unsigned" "$sig"
}

# Calls the API as the app itself. The JWT goes to curl through stdin (--config -), never argv.
app_api() {
  local method=$1 path=$2 out status
  out=$(mktemp)
  status=$(curl -sS -o "$out" -w '%{http_code}' -X "$method" --config - "$API$path" <<EOF
header = "Authorization: Bearer $(make_jwt)"
header = "Accept: application/vnd.github+json"
header = "X-GitHub-Api-Version: 2022-11-28"
EOF
  ) || { rm -f "$out"; die 3 "request failed: $method $path"; }
  if [[ "$status" != 2* ]]; then
    printf 'gh-app.sh: %s %s returned HTTP %s: ' "$method" "$path" "$status" >&2
    cat "$out" >&2; echo >&2; rm -f "$out"; exit 3
  fi
  cat "$out"; rm -f "$out"
}

# Prints a valid installation token on stdout for internal use; refreshes 5 minutes before expiry.
installation_token() {
  need_installation
  local cache="$CACHE_DIR/token-$GH_APP_ID-$GH_APP_INSTALLATION_ID.json"
  local cached
  if [[ -f "$cache" ]] && cached=$(python3 - "$cache" <<'PY'
import json, sys, datetime
try:
    d = json.load(open(sys.argv[1]))
    exp = datetime.datetime.fromisoformat(d["expires_at"].replace("Z", "+00:00"))
    left = (exp - datetime.datetime.now(datetime.timezone.utc)).total_seconds()
except Exception:
    sys.exit(1)
if left <= 300:
    sys.exit(1)
print(d["token"])
PY
  ); then
    printf '%s\n' "$cached"
    return
  fi
  (umask 077; mkdir -p "$CACHE_DIR")
  local body token
  body=$(app_api POST "/app/installations/$GH_APP_INSTALLATION_ID/access_tokens")
  token=$(printf '%s' "$body" | python3 -c 'import json,sys; print(json.load(sys.stdin)["token"])') \
    || die 3 "unexpected token response from GitHub"
  (umask 077; printf '%s' "$body" > "$cache.tmp" && mv "$cache.tmp" "$cache")
  printf '%s\n' "$token"
}

cmd=${1:-}
[[ -n "$cmd" ]] || { usage >&2; exit 1; }
shift || true

case "$cmd" in
  -h|--help) usage ;;
  installations)
    load_config
    list=$(app_api GET /app/installations)
    printf '%s' "$list" | python3 -c '
import json, sys
print(json.dumps([{"id": i["id"], "account": i["account"]["login"], "repository_selection": i.get("repository_selection")} for i in json.load(sys.stdin)], indent=2))'
    ;;
  identity)
    load_config; need_installation
    app=$(app_api GET /app)
    inst=$(app_api GET "/app/installations/$GH_APP_INSTALLATION_ID")
    python3 - "$app" "$inst" <<'PY'
import json, sys
app, inst = json.loads(sys.argv[1]), json.loads(sys.argv[2])
print(json.dumps({
    "app": app.get("slug"),
    "bot_login": f'{app.get("slug")}[bot]',
    "installation_id": inst.get("id"),
    "account": inst.get("account", {}).get("login"),
    "account_type": inst.get("account", {}).get("type"),
    "repository_selection": inst.get("repository_selection"),
    "permissions": inst.get("permissions"),
}, indent=2))
PY
    ;;
  refresh)
    load_config
    rm -f "$CACHE_DIR"/token-"$GH_APP_ID"-*.json
    echo "cache cleared" >&2
    ;;
  gh)
    load_config
    token=$(installation_token)
    GH_TOKEN=$token exec gh "$@"
    ;;
  run)
    load_config
    [[ "${1:-}" == "--" ]] && shift
    [[ $# -gt 0 ]] || die 1 "run needs a command: gh-app.sh run -- <cmd...>"
    token=$(installation_token)
    GH_TOKEN=$token exec "$@"
    ;;
  *) usage >&2; die 1 "unknown command: $cmd" ;;
esac
