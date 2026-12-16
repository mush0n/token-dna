#!/bin/sh
# Source this file from the repository root. Keep credentials out of argv.
. ./.env.indexer
export TOKENDNA_DATABASE_URL="postgres://tokendna:${TOKENDNA_DB_PASSWORD:?}@127.0.0.1:55436/tokendna?sslmode=disable"
if [ -n "${BSC_LOG_RPC_URL:-}" ]; then export BSC_LOG_RPC_URL; fi
if [ -n "${BSC_RPC_URL:-}" ]; then export BSC_RPC_URL; fi
