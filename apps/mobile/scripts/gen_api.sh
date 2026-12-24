#!/usr/bin/env bash
set -euo pipefail

# Generates strongly typed Dart API client from ../../openapi.json
ROOT="$(cd "$(dirname "$0")/.." && pwd)"
cd "$ROOT"

dart run swagger_parser \
  --schema-path ../../openapi.json \
  --output-directory lib/api/generated \
  --name oasis_api
