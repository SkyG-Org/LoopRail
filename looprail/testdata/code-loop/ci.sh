#!/bin/sh
# A dummy CI: it passes when the checkout has no conflict markers.
! grep -rq '^<<<<<<< ' . 2>/dev/null
