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

printf 'window.__PLAYBACK_CONFIG__ = ' > /usr/share/nginx/playback/config.js
jq -n \
  --arg apiUrl "${PLAYBACK_API_BASE_URL:-https://api.flightstrips.dk}" \
  --arg authDomain "${PLAYBACK_OIDC_AUTH_DOMAIN:-auth.flightstrips.dk}" \
  --arg clientId "${PLAYBACK_OIDC_CLIENT_ID:-${OIDC_FRONTEND_CLIENT_ID}}" \
  --arg audience "${OIDC_AUDIENCE}" \
  --arg connection "${OIDC_CONNECTION}" \
  --arg pmtilesUrl "${PLAYBACK_PMTILES_URL:-}" \
  '{apiUrl:$apiUrl,authDomain:$authDomain,clientId:$clientId,audience:$audience,connection:$connection,pmtilesUrl:$pmtilesUrl}' \
  >> /usr/share/nginx/playback/config.js
printf ';\n' >> /usr/share/nginx/playback/config.js

exec nginx -g "daemon off;"
