#!/bin/sh
deployment_version="${APP_VERSION:-$(date -u +"%Y-%m-%dT%H:%M:%SZ")}"

cat > /usr/share/nginx/html/config.js <<EOF
window.__APP_CONFIG__ = {
  deploymentVersion: "${deployment_version}",
  wsUrl: "${WS_URL}",
  apiBaseUrl: "${API_BASE_URL}",
  clientId: "${OIDC_FRONTEND_CLIENT_ID}",
  audience: "${OIDC_AUDIENCE}",
  connection: "${OIDC_CONNECTION}",
  chartfoxClientId: "${CHARTFOX_CLIENT_ID}",
  posthogKey: "${POSTHOG_KEY}",
  posthogHost: "${POSTHOG_HOST}",
};
EOF

cat > /usr/share/nginx/html/version.json <<EOF
{"deploymentVersion":"${deployment_version}"}
EOF

playback_api_url="${PLAYBACK_API_BASE_URL:-https://api.flightstrips.dk}"
playback_auth_domain="${PLAYBACK_OIDC_AUTH_DOMAIN:-auth.flightstrips.dk}"
playback_pmtiles_url="${PLAYBACK_PMTILES_URL:-}"

# The sign-in domain is the only value written into the security headers, so it
# must be a bare host[:port]. Reject whitespace and control characters first:
# grep matches line by line, so a newline could otherwise smuggle a second line
# past the pattern.
case "$playback_auth_domain" in
  *[![:graph:]]*|'')
    echo "PLAYBACK_OIDC_AUTH_DOMAIN must be a plain host name, got: $playback_auth_domain" >&2; exit 1 ;;
esac
playback_auth_origin="https://$playback_auth_domain"
printf '%s' "$playback_auth_origin" | grep -Eqx 'https://[A-Za-z0-9.-]+(:[0-9]{1,5})?' || {
  echo "PLAYBACK_OIDC_AUTH_DOMAIN must be a plain host name, got: $playback_auth_domain" >&2; exit 1; }

# Render the playback security headers from their template on every start, so a
# restart with a different domain never reuses an earlier rendering.
headers_template=/etc/nginx/playback-headers.conf.template
headers_file=/etc/nginx/playback-headers.conf
sed -e "s#__PLAYBACK_AUTH_ORIGIN__#$playback_auth_origin#g" \
  "$headers_template" > "$headers_file.tmp" && mv "$headers_file.tmp" "$headers_file" || {
  echo "Could not write $headers_file from $headers_template" >&2; exit 1; }

printf 'window.__PLAYBACK_CONFIG__ = ' > /usr/share/nginx/playback/config.js
jq -n \
  --arg apiUrl "$playback_api_url" \
  --arg authDomain "$playback_auth_domain" \
  --arg clientId "${PLAYBACK_OIDC_CLIENT_ID:-${OIDC_FRONTEND_CLIENT_ID}}" \
  --arg audience "${OIDC_AUDIENCE}" \
  --arg connection "${OIDC_CONNECTION}" \
  --arg pmtilesUrl "$playback_pmtiles_url" \
  '{apiUrl:$apiUrl,authDomain:$authDomain,clientId:$clientId,audience:$audience,connection:$connection,pmtilesUrl:$pmtilesUrl}' \
  >> /usr/share/nginx/playback/config.js
printf ';\n' >> /usr/share/nginx/playback/config.js

exec nginx -g "daemon off;"
