#!/bin/sh
# call.sh DOMAIN ACTION DEVICE: prints the Home Assistant call for ACTION on
# DEVICE, and sets it as the output request. It calls nothing.
domain=$1 action=$2 device=$3
url="http://homeassistant.local:8123/api/services/$domain/$action"
body="{\"entity_id\": \"$device\"}"
request="curl -X POST $url -H 'Authorization: Bearer \$HA_TOKEN' -H 'Content-Type: application/json' -d '$body'"
echo "$request"
escaped=$(printf '%s' "$request" | sed 's/\\/\\\\/g; s/"/\\"/g')
printf '{"request":"%s"}' "$escaped" > "$LOOPRAIL_OUTPUTS"
