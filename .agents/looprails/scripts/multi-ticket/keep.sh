#!/bin/sh
# usage: keep.sh <issue>
echo "$1" >> "$NBOT_LR_RUN_DIR/kept.txt"
