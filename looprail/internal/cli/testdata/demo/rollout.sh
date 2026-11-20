#!/bin/sh
# rollout.sh STAGE ARGS...: one stage of the foreach demo's dummy rollout. Each
# stage waits one to four seconds, prints what it did, and sets its outputs. It
# deploys nothing. The migrations check and the probe of eu-west/b fail their
# first try on purpose, and count their tries in the run folder.
stage=$1
shift
ms=$(( $(od -An -N2 -tu2 /dev/urandom) % 3001 + 1000 ))
sleep "$(awk -v ms="$ms" 'BEGIN { printf "%.3f", ms / 1000 }')"
out() { printf '%s' "$1" > "$LOOPRAIL_OUTPUTS"; }

case $stage in
  plan)
    echo "plan: 3 regions, 5 services, 14 preflight checks and no hotfixes (waited ${ms}ms)"
    out '{
      "regions": [{"region": "eu-west"}, {"region": "us-east"}, {"region": "ap-south"}],
      "services": [
        {"service": "api", "public": true},
        {"service": "web", "public": true},
        {"service": "worker", "public": false},
        {"service": "billing", "public": true},
        {"service": "search", "public": false}
      ],
      "checks": ["dns", "tls", "disk", "memory", "cpu", "quota", "secrets", "migrations", "feature-flags", "rate-limits", "backups", "alerts", "on-call", "changelog"],
      "hotfixes": []
    }' ;;
  check)
    if [ "$1" = migrations ]; then
      counter="$LOOPRAIL_CURRENT_RUN_DIR/check-migrations.tries"
      tries=$(( $(cat "$counter" 2>/dev/null || echo 0) + 1 ))
      echo "$tries" > "$counter"
      if [ "$tries" = 1 ]; then
        echo "preflight: migrations are behind on try $tries, so the run goes back to plan" >&2
        exit 1
      fi
    fi
    echo "preflight: $1 is fine (waited ${ms}ms)" ;;
  build)
    echo "build: $1 built as registry.local/$1:2026.11 (waited ${ms}ms)"
    out "{\"image\": \"registry.local/$1:2026.11\", \"size_mb\": $(( ms / 20 ))}" ;;
  publish)
    echo "publish: pushed $2 for $1 (waited ${ms}ms)" ;;
  backport)
    echo "backport: $1 (waited ${ms}ms)" ;;
  zones)
    region=$1
    case $region in
      eu-west) zones="a b c" ;;
      us-east) zones="a b" ;;
      *) zones="a" ;;
    esac
    list=
    for z in $zones; do list="$list${list:+, }{\"region\": \"$region\", \"zone\": \"$z\"}"; done
    echo "zones: $region has $zones (waited ${ms}ms)"
    out "{\"zones\": [$list]}" ;;
  hosts)
    region=$1 zone=$2
    list=
    for h in 1 2 3; do list="$list${list:+, }\"$region-$zone-$h\""; done
    echo "hosts: $region/$zone has 3 hosts (waited ${ms}ms)"
    out "{\"hosts\": [$list]}" ;;
  drain)
    echo "drain: $1 drained (waited ${ms}ms)" ;;
  canary)
    echo "canary: $1/$2 runs the new release on one host (waited ${ms}ms)" ;;
  probe)
    region=$1 zone=$2
    counter="$LOOPRAIL_CURRENT_RUN_DIR/probe-$region-$zone.tries"
    tries=$(( $(cat "$counter" 2>/dev/null || echo 0) + 1 ))
    echo "$tries" > "$counter"
    if [ "$region/$zone" = eu-west/b ] && [ "$tries" = 1 ]; then
      echo "probe: $region/$zone answers 503 on try $tries, so the canary goes again" >&2
      exit 1
    fi
    echo "probe: $region/$zone is healthy on try $tries (waited ${ms}ms)" ;;
  announce)
    echo "announce: $1 runs the new release (waited ${ms}ms)" ;;
  summary)
    report="preflight $1, publish $2, backport $3, rollout $4"
    echo "summary: $report"
    out "{\"report\": \"$report\"}" ;;
  *)
    echo "rollout.sh: unknown stage $stage" >&2
    exit 2 ;;
esac
