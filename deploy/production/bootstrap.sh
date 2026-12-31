#!/usr/bin/env bash
# Converge the swallow-side records of the single-VM production installation through the
# published api-server HTTP contracts (auth-login, sites-integrations, site-automation,
# local-repository, ssh-keys, provisioning). It never touches swallow internals or MongoDB
# directly.
#
# Usage: bootstrap.sh apply | verify | site-id
#   apply   idempotent: find or create the Site, register (or re-key) the co-located MAAS as
#           its provisioner Integration with the rack's virsh public key as its
#           virshSshPublicKey setting, register the installation's Prometheus as the Site's
#           metrics Integration with the installation's prom-label-proxy as its labelProxyUrl
#           setting, register (or re-key) the installation's Pulp as the Site's repository
#           Integration with the address Servers reach it at as its contentOrigin setting, write
#           the Local Repository's first spec (the default source, not yet serving deployments)
#           only while its spec has never been written and the Site automation defaults only when
#           the Site has none, then wait for the Integration to sync and for the official
#           ubuntu/noble amd64 OS Image to appear complete in the catalog
#   verify  read-only checks for `swallowctl doctor`
#   site-id read-only: print the installation Site's id, which swallowctl renders into the
#           Prometheus exporter discovery
#
# Access Keys are deliberately not created: the user uploads their own.
# Environment overrides: SWALLOW_HTTP_PORT, SWALLOW_SITE_NAME (default "default"),
# SWALLOW_MAAS_ENDPOINT (default SWALLOW_MAAS_URL, the address machines use to reach the
# co-located MAAS, which the API containers reach too; the Dashboard pre-fills a Boot ISO's rack
# address from it), SWALLOW_SSH_KNOWN_HOSTS, SWALLOW_BOOTSTRAP_TIMEOUT (seconds). SWALLOW_ADDRESS
# and SWALLOW_PULP_PORT (default 8080) give the repository Integration's contentOrigin, as they give
# Pulp's CONTENT_ORIGIN in compose.yaml.
set -euo pipefail

command_name="${1:-}"
script_dir="$(cd -- "$(dirname -- "${BASH_SOURCE[0]}")" && pwd)"
# shellcheck source=env.sh
source "${script_dir}/env.sh"
load_installation_env "${script_dir}/.env"
secrets_dir="${script_dir}/secrets"
base_url="http://127.0.0.1:${SWALLOW_HTTP_PORT:-80}/api/v1"
site_name="${SWALLOW_SITE_NAME:-default}"
maas_endpoint="${SWALLOW_MAAS_ENDPOINT:-${SWALLOW_MAAS_URL:-http://host.docker.internal:5240/MAAS}}"
wait_timeout="${SWALLOW_BOOTSTRAP_TIMEOUT:-900}"
# The Compose services the api-server reads metrics from (compose.yaml): the Site Prometheus, and
# the prom-label-proxy in front of it for queries confined to one Platform.
prometheus_endpoint="http://prometheus:9090"
label_proxy_url="http://prom-label-proxy:8080"
# The installation's Pulp, the Site's Local Repository (compose.yaml): the api-server calls its API
# through pulp-web on the control network, and deployed Servers read content where pulp-web is
# published, which is also Pulp's CONTENT_ORIGIN.
pulp_endpoint="http://pulp-web:8080"
pulp_content_origin="http://${SWALLOW_ADDRESS:-}:${SWALLOW_PULP_PORT:-8080}"
# The Site's OS package source is a user source of the Local Repository, not a module declaration;
# apply writes it into a spec that has never been written, in mode upstream.
ubuntu_source='{"name":"ubuntu","format":"deb","url":"http://archive.ubuntu.com/ubuntu/",
  "suites":["noble","noble-updates","noble-security"],"components":["main","universe"],
  "architectures":["amd64"]}'
image_id="ubuntu/noble"
image_arch="amd64"
token=""

log() { printf '[bootstrap] %s\n' "$*"; }
die() { printf '[bootstrap] %s\n' "$*" >&2; exit 1; }

secret() {
  [[ -s "${secrets_dir}/$1" ]] || die "missing secret: secrets/$1"
  printf '%s' "$(<"${secrets_dir}/$1")"
}

# api performs one authenticated request and prints the body. It fails on any non-2xx status
# so callers never parse an error envelope as a resource.
api() {
  local method="$1" path="$2"
  shift 2
  curl --fail-with-body --silent --show-error --max-time 60 -X "${method}" \
    -H "Authorization: Bearer ${token}" -H 'Content-Type: application/json' \
    "${base_url}${path}" "$@"
}

# api_status performs one authenticated GET and prints only the HTTP status, writing the
# body to the given file, for reads where 404 is an expected answer.
api_status() {
  local path="$1" body_file="$2"
  curl --silent --show-error --max-time 60 -o "${body_file}" -w '%{http_code}' \
    -H "Authorization: Bearer ${token}" "${base_url}${path}"
}

login() {
  local password
  password="$(secret bootstrap-admin-password)"
  token="$(curl --fail-with-body --silent --show-error --max-time 30 -X POST "${base_url}/auth/login" \
    -H 'Content-Type: application/json' \
    --data-binary @- <<<"$(jq -nc --arg password "${password}" '{username:"admin",password:$password}')" |
    jq -er '.accessToken')" || die "cannot log in as admin at ${base_url}"
}

find_site_id() {
  api GET /sites | jq -r --arg name "${site_name}" 'first((.items? // .)[] | select(.name == $name) | .id) // empty'
}

find_maas_integration_id() {
  local site_id="$1"
  api GET "/integrations?siteId=${site_id}&kind=provisioner" |
    jq -r 'first((.items? // .)[] | select(.providerKind == "maas") | .id) // empty'
}

ensure_site() {
  local site_id
  site_id="$(find_site_id)"
  if [[ -z "${site_id}" ]]; then
    site_id="$(api POST /sites --data-binary "$(jq -nc --arg name "${site_name}" \
      '{name:$name,description:"Created by swallowctl install"}')" | jq -er '.id')"
    log "created Site '${site_name}' (${site_id})" >&2
  fi
  printf '%s' "${site_id}"
}

# ensure_integration registers the co-located MAAS once. On a rerun it replaces only the
# write-only credential, so a re-initialized MAAS (new API key) is picked up without
# recreating the Integration and the Server identities mapped to it.
ensure_integration() {
  local site_id="$1" integration_id credential
  credential="$(secret maas-api-key)"
  integration_id="$(find_maas_integration_id "${site_id}")"
  if [[ -z "${integration_id}" ]]; then
    integration_id="$(api POST /integrations --data-binary "$(jq -nc \
      --arg site "${site_id}" --arg endpoint "${maas_endpoint}" --arg credential "${credential}" \
      '{siteId:$site,kind:"provisioner",providerKind:"maas",name:"maas",endpoint:$endpoint,credential:$credential}')" |
      jq -er '.id')"
    log "registered the MAAS provisioner Integration (${integration_id}) -> ${maas_endpoint}" >&2
  else
    api PUT "/integrations/${integration_id}/credential" \
      --data-binary "$(jq -nc --arg credential "${credential}" '{credential:$credential}')" >/dev/null
    log "MAAS provisioner Integration already present (${integration_id}); credential refreshed" >&2
  fi
  printf '%s' "${integration_id}"
}

# ensure_virsh_key records the rack's virsh SSH public key (secrets/maas-virsh-ssh.pub, written by
# local-maas.sh) as the Integration's virshSshPublicKey setting (decision 055), so swallow can
# authorize it on a hypervisor when it enrolls that hypervisor's virtual machines. An update
# replaces the whole settings map, so the current settings are merged rather than overwritten.
ensure_virsh_key() {
  local integration_id="$1" key settings
  [[ -s "${secrets_dir}/maas-virsh-ssh.pub" ]] || { log 'no MAAS virsh public key to record; skipped'; return 0; }
  key="$(sed -n '1p' "${secrets_dir}/maas-virsh-ssh.pub")"
  settings="$(api GET "/integrations/${integration_id}" | jq -c '.settings // {}')"
  if [[ "$(jq -r '.virshSshPublicKey // ""' <<<"${settings}")" == "${key}" ]]; then
    return 0
  fi
  api PATCH "/integrations/${integration_id}" --data-binary "$(jq -nc --argjson settings "${settings}" --arg key "${key}" \
    '{settings: ($settings + {virshSshPublicKey: $key})}')" >/dev/null
  log 'recorded the MAAS rack virsh public key on the provisioner Integration'
}

virsh_key_recorded() {
  local key
  key="$(sed -n '1p' "${secrets_dir}/maas-virsh-ssh.pub")"
  api GET "/integrations/$1" | jq -e --arg key "${key}" '.settings.virshSshPublicKey == $key' >/dev/null
}

# site_metrics_integration prints the Site's metrics Integration as JSON, or nothing. The API keeps
# at most one per Site.
site_metrics_integration() {
  api GET "/integrations?siteId=$1&kind=metrics" | jq -c 'first((.items? // .)[]) // empty'
}

# ensure_metrics_integration registers the installation's Prometheus as the Site's metrics
# Integration, with the installation's prom-label-proxy as its labelProxyUrl setting. A Site has at
# most one, so an existing one (a Prometheus the user registered, for example) is never duplicated:
# it keeps its id, name, and other settings (Alertmanager, Grafana), and only its endpoint and
# labelProxyUrl are pointed at this installation's services when they differ. An update replaces
# the whole settings map, so labelProxyUrl is merged into the current settings.
ensure_metrics_integration() {
  local site_id="$1" integration integration_id patch
  integration="$(site_metrics_integration "${site_id}")"
  if [[ -z "${integration}" ]]; then
    integration_id="$(api POST /integrations --data-binary "$(jq -nc \
      --arg site "${site_id}" --arg endpoint "${prometheus_endpoint}" --arg labelProxyUrl "${label_proxy_url}" \
      '{siteId:$site,kind:"metrics",providerKind:"prometheus",name:"site-prometheus",endpoint:$endpoint,
        settings:{labelProxyUrl:$labelProxyUrl}}')" |
      jq -er '.id')"
    log "registered the Site Prometheus as the metrics Integration (${integration_id}) -> ${prometheus_endpoint}, label proxy ${label_proxy_url}"
    return 0
  fi
  integration_id="$(jq -r '.id' <<<"${integration}")"
  patch="$(jq -c --arg endpoint "${prometheus_endpoint}" --arg labelProxyUrl "${label_proxy_url}" '
    (if .endpoint != $endpoint then {endpoint: $endpoint} else {} end) +
    (if (.settings // {}).labelProxyUrl != $labelProxyUrl
      then {settings: ((.settings // {}) + {labelProxyUrl: $labelProxyUrl})} else {} end)' <<<"${integration}")"
  if [[ "${patch}" == '{}' ]]; then
    log "metrics Integration already reads the Site Prometheus and its label proxy (${integration_id})"
    return 0
  fi
  api PATCH "/integrations/${integration_id}" --data-binary "${patch}" >/dev/null
  log "pointed the metrics Integration (${integration_id}) at the Site Prometheus (${prometheus_endpoint}) and its label proxy (${label_proxy_url})"
}

metrics_integration_reads_prometheus() {
  site_metrics_integration "$1" | jq -e --arg endpoint "${prometheus_endpoint}" '.endpoint == $endpoint' >/dev/null
}

metrics_integration_has_label_proxy() {
  site_metrics_integration "$1" | jq -e --arg url "${label_proxy_url}" '.settings.labelProxyUrl == $url' >/dev/null
}

# site_repository_integration prints the Site's repository Integration as JSON, or nothing. The API
# keeps at most one per Site.
site_repository_integration() {
  api GET "/integrations?siteId=$1&kind=repository" | jq -c 'first((.items? // .)[]) // empty'
}

# ensure_repository_integration registers the installation's Pulp as the Site's repository
# Integration, with the address Servers reach it at as its contentOrigin setting and the Pulp admin
# password as its credential. A Site has at most one, so an existing one keeps its id, name, and
# other settings: only its endpoint and contentOrigin are pointed at this installation's Pulp when
# they differ (an update replaces the whole settings map, so contentOrigin is merged into the
# current settings), and its write-only credential is replaced on every run.
ensure_repository_integration() {
  local site_id="$1" integration integration_id credential patch
  [[ -n "${SWALLOW_ADDRESS:-}" ]] ||
    die 'SWALLOW_ADDRESS is not set: deployed Servers reach the Local Repository at it (swallowctl writes it to .env)'
  credential="$(secret pulp-admin-password)"
  integration="$(site_repository_integration "${site_id}")"
  if [[ -z "${integration}" ]]; then
    integration_id="$(api POST /integrations --data-binary "$(jq -nc \
      --arg site "${site_id}" --arg endpoint "${pulp_endpoint}" --arg origin "${pulp_content_origin}" \
      --arg credential "${credential}" \
      '{siteId:$site,kind:"repository",providerKind:"pulp",name:"local-repository",endpoint:$endpoint,
        settings:{contentOrigin:$origin},credential:$credential}')" |
      jq -er '.id')"
    log "registered the installation's Pulp as the repository Integration (${integration_id}) -> ${pulp_endpoint}, content at ${pulp_content_origin}"
    return 0
  fi
  integration_id="$(jq -r '.id' <<<"${integration}")"
  patch="$(jq -c --arg endpoint "${pulp_endpoint}" --arg origin "${pulp_content_origin}" '
    (if .endpoint != $endpoint then {endpoint: $endpoint} else {} end) +
    (if (.settings // {}).contentOrigin != $origin
      then {settings: ((.settings // {}) + {contentOrigin: $origin})} else {} end)' <<<"${integration}")"
  if [[ "${patch}" != '{}' ]]; then
    api PATCH "/integrations/${integration_id}" --data-binary "${patch}" >/dev/null
    log "pointed the repository Integration (${integration_id}) at the installation's Pulp (${pulp_endpoint}, content at ${pulp_content_origin})"
  fi
  api PUT "/integrations/${integration_id}/credential" \
    --data-binary "$(jq -nc --arg credential "${credential}" '{credential:$credential}')" >/dev/null
  log "repository Integration present (${integration_id}); credential refreshed"
}

repository_integration_reads_pulp() {
  site_repository_integration "$1" | jq -e --arg endpoint "${pulp_endpoint}" --arg origin "${pulp_content_origin}" \
    '.endpoint == $endpoint and .settings.contentOrigin == $origin' >/dev/null
}

# ensure_repository_spec writes the Site's first Local Repository spec only while it has never been
# written (generation 0), so a user's later edits survive every rerun, switching the mode or
# removing every source included. That spec is in mode upstream: the Site's deployments fetch their
# artifacts from the upstreams their modules declare until a user chooses cache or offline. It holds
# the default user source, the Ubuntu archive deployed Servers take their OS packages from once they
# do. The write carries the generation it read: a concurrent change refuses it (409), and the next
# apply reads again.
ensure_repository_spec() {
  local site_id="$1" status body spec
  body="$(mktemp)"
  status="$(api_status "/sites/${site_id}/local-repository" "${body}")"
  spec="$(jq -c '.spec // {}' "${body}" 2>/dev/null || true)"
  rm -f -- "${body}"
  [[ "${status}" == 200 ]] || die "reading the Site's Local Repository returned HTTP ${status}"
  if jq -e '(.generation // 0) > 0' <<<"${spec}" >/dev/null; then
    log 'Local Repository spec already written; left unchanged'
    return 0
  fi
  api PUT "/sites/${site_id}/local-repository/spec" --data-binary "$(jq -nc \
    --argjson source "${ubuntu_source}" '{generation:0,mode:"upstream",sources:[$source]}')" >/dev/null
  log "Local Repository: added the default source 'ubuntu' ($(jq -r '.url' <<<"${ubuntu_source}")); deployments fetch from the upstreams until its mode is cache or offline"
}

# ensure_automation writes defaults only for a Site with no configuration, so a user's
# later edits survive every rerun. Automation is enabled (Ansible Tasks refuse to run
# otherwise) with no playbook mappings: every deployment, Kubernetes included, runs the
# playbook its release names, and a mapping is only an override. Without user-supplied
# known_hosts the static block is a comment: the executor scans each target's host key per
# run and merges this block.
# Automation always logs in with the Deployment Key (decision 039), so no Site credential is
# written; a user adds a become password later only if their hosts need one.
ensure_automation() {
  local site_id="$1" status body known_hosts
  local scanned_note="# swallow scans each target's SSH host key at run time; add static entries for hosts it cannot scan"
  body="$(mktemp)"
  status="$(api_status "/sites/${site_id}/automation" "${body}")"
  rm -f -- "${body}"
  case "${status}" in
    200) log 'Site automation already configured; left unchanged'; return 0 ;;
    404) ;;
    *) die "reading Site automation returned HTTP ${status}" ;;
  esac
  known_hosts="${SWALLOW_SSH_KNOWN_HOSTS:-${scanned_note}}"
  api PUT "/sites/${site_id}/automation" --data-binary "$(jq -nc --arg knownHosts "${known_hosts}" \
    '{enabled:true,sshPort:22,knownHosts:$knownHosts,playbookMappings:{}}')" >/dev/null
  log 'Site automation enabled with the Deployment Key and no playbook mappings'
}

# automation_runnable mirrors the site-automation contract's rule for Ansible Tasks: automation
# enabled and the Deployment Key present (credentialSource=deploymentKey).
automation_runnable() {
  api GET "/sites/$1/automation" | jq -e '.enabled and .credentialSource == "deploymentKey"' >/dev/null
}

integration_synced() {
  api GET "/integrations/$1" | jq -e '.sync.lastSucceededAt != null and .sync.lastError == null' >/dev/null
}

# integration_last_error prints the provider error the Integration last reported, so a failed
# wait or check says why (for example an unreachable endpoint or a rejected API key).
integration_last_error() {
  api GET "/integrations/$1" 2>/dev/null | jq -r '.sync.lastError // "none reported yet"' 2>/dev/null ||
    printf 'unknown'
}

catalog_has_image() {
  api GET "/provisioning/images?integrationId=$1" | jq -e --arg id "${image_id}" --arg arch "${image_arch}" \
    'any(.[]; .id == $id and .architecture == $arch and ((.sizeBytes // 0) > 0))' >/dev/null
}

deployment_key_present() {
  api GET /ssh-keys | jq -e 'any((.items? // .)[]; .purpose == "deployment")' >/dev/null
}

wait_until() {
  local description="$1"
  shift
  local deadline=$((SECONDS + wait_timeout))
  until "$@" 2>/dev/null; do
    (( SECONDS < deadline )) || return 1
    sleep 10
  done
  log "${description}: ok"
}

apply() {
  local site_id integration_id
  login
  site_id="$(ensure_site)"
  integration_id="$(ensure_integration "${site_id}")"
  ensure_virsh_key "${integration_id}"
  ensure_metrics_integration "${site_id}"
  ensure_repository_integration "${site_id}"
  ensure_repository_spec "${site_id}"
  ensure_automation "${site_id}"
  deployment_key_present || die 'the Deployment Key is missing; run swallowctl install'
  wait_until 'MAAS Integration sync' integration_synced "${integration_id}" ||
    die "timed out after ${wait_timeout}s waiting for the MAAS Integration to sync (last error: $(integration_last_error "${integration_id}"))"
  wait_until "${image_id} ${image_arch} in the OS Image catalog" catalog_has_image "${integration_id}" ||
    die "timed out after ${wait_timeout}s waiting for a complete ${image_id} ${image_arch} in the OS Image catalog"
}

report() {
  local description="$1"
  shift
  if "$@" 2>/dev/null; then
    printf 'ok    %s\n' "${description}"
  else
    printf 'FAIL  %s\n' "${description}"
    return 1
  fi
}

verify() {
  local site_id integration_id failed=0
  login
  printf 'ok    admin login through the Dashboard proxy\n'
  report 'Deployment Key exists' deployment_key_present || failed=1
  site_id="$(find_site_id)"
  if [[ -z "${site_id}" ]]; then
    printf "FAIL  Site '%s' exists\n" "${site_name}"
    return 1
  fi
  printf "ok    Site '%s' exists\n" "${site_name}"
  report 'Site automation is enabled with an effective SSH key' automation_runnable "${site_id}" || failed=1
  report "metrics Integration reads the Site Prometheus (${prometheus_endpoint})" \
    metrics_integration_reads_prometheus "${site_id}" || failed=1
  report "metrics Integration names the Site's prom-label-proxy (labelProxyUrl ${label_proxy_url})" \
    metrics_integration_has_label_proxy "${site_id}" || failed=1
  report "repository Integration reads the installation's Pulp (${pulp_endpoint}, content at ${pulp_content_origin})" \
    repository_integration_reads_pulp "${site_id}" || failed=1
  integration_id="$(find_maas_integration_id "${site_id}")"
  if [[ -z "${integration_id}" ]]; then
    printf 'FAIL  MAAS provisioner Integration is registered\n'
    return 1
  fi
  if ! report 'MAAS provisioner Integration synced without error' integration_synced "${integration_id}"; then
    printf '      last error: %s\n' "$(integration_last_error "${integration_id}")"
    failed=1
  fi
  report "OS Image catalog lists a complete ${image_id} ${image_arch}" catalog_has_image "${integration_id}" || failed=1
  if [[ -s "${secrets_dir}/maas-virsh-ssh.pub" ]]; then
    report 'MAAS provisioner Integration records the rack virsh public key' virsh_key_recorded "${integration_id}" || failed=1
  fi
  return "${failed}"
}

# print_site_id prints only the Site's id, so swallowctl can capture it; it creates nothing.
print_site_id() {
  local site_id
  login
  site_id="$(find_site_id)"
  [[ -n "${site_id}" ]] || die "Site '${site_name}' does not exist; run bootstrap.sh apply"
  printf '%s\n' "${site_id}"
}

case "${command_name}" in
  apply) apply ;;
  verify) verify ;;
  site-id) print_site_id ;;
  *) printf 'usage: bootstrap.sh {apply|verify|site-id}\n' >&2; exit 2 ;;
esac
