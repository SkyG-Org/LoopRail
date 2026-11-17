#!/bin/sh
# check.sh ID DEVICES DEVICE ACTION: waits one to three seconds, then fails
# unless DEVICE is one of the space separated DEVICES. Sub-ask 4 always fails.
id=$1 devices=$2 device=$3 action=$4
ms=$(( $(od -An -N2 -tu2 /dev/urandom) % 2001 + 1000 ))
sleep "$(awk -v ms="$ms" 'BEGIN { printf "%.3f", ms / 1000 }')"
if [ "$id" = 4 ]; then
  echo "verify: policy: sub-ask 4 ($action on $device) needs a person to look at it" >&2
  exit 1
fi
for d in $devices; do
  if [ "$d" = "$device" ]; then
    echo "verify: $device is in the house's list (waited ${ms}ms)"
    exit 0
  fi
done
echo "verify: $device is not one of the house's devices" >&2
exit 1
