#!/bin/sh
# verify.sh DEVICES DEVICE ACTION: fails unless DEVICE is one of the space
# separated DEVICES and ACTION suits its domain, and sets the domain.
devices=$1 device=$2 action=$3
found=
for d in $devices; do
  [ "$d" = "$device" ] && found=1
done
if [ -z "$found" ]; then
  echo "verify: $device is not one of the house's devices" >&2
  exit 1
fi
domain=${device%%.*}
case "$action:$domain" in
  lock:lock | unlock:lock) ;;
  lock:* | unlock:*)
    echo "verify: $action only suits a lock, and $device is a $domain" >&2
    exit 1 ;;
esac
echo "verify: $device is a $domain, and $action suits it"
printf '{"domain":"%s"}' "$domain" > "$LOOPRAIL_OUTPUTS"
