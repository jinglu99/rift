#!/bin/sh
out=$(gofmt -l "$@")
if [ -n "$out" ]; then
  echo "gofmt needed (run: make fmt):"
  echo "$out"
  exit 1
fi
