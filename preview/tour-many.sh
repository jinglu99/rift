#!/bin/bash
# the same for what many.py played: the latest five, the earlier ones, and what is behind 还有几件
. "$(cd "$(dirname "$0")" && pwd)/a.sh"
start; boss; shot many-1end; for k in 1 2 3 4; do $A shell input swipe 760 900 760 1700 200; done; sleep 2
tap 'Button.*进展，'; sleep 2; shot many-2five; tap '更早的'; sleep 2; shot many-3all; start; boss; tap '还有 4 件'; sleep 2; shot many-4rest
