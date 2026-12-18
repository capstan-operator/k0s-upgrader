#!/usr/bin/env sh
set -eu

go list -m -f '{{.Dir}}' github.com/capstan-operator/capstan
