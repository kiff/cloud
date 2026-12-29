#!/usr/bin/env bash
# ci-postgres.sh: a fresh Postgres 16 for a CI job, from the one GitHub's own machine has. Nothing is fetched.
#
# The tests ran on Docker's image, pulled with no login: Docker Hub refused it on 16 Dec, and its public mirror, whose limit
# is shared with everybody on the same machines, on 23 Dec. Each time every pull request and every deploy stood still.
#
# The cluster is made as that image makes its own: user postgres, password test, UTF-8, en_US order, port 5432.
# It gives what production's gives, 174 connections (runtime.AccountConns has the sum) and 3 kept for the superuser, and not
# Postgres' own 100: some end-to-end tests run KIFF twice at once, as a deploy does, and the two may take 164.
# The machine is ubuntu-24.04 in the workflows: ubuntu-latest has another Postgres, and this refuses any but 16.
set -euo pipefail

bin=/usr/lib/postgresql/16/bin
[ -x "$bin/initdb" ] || { echo "::error::this machine has no Postgres 16 ($(ls /usr/lib/postgresql 2>/dev/null | tr '\n' ' ')): run the job on ubuntu-24.04"; exit 1; }
locale -a | grep -qix 'en_US\.utf-\?8' || sudo locale-gen en_US.UTF-8

d=$(mktemp -d "${RUNNER_TEMP:-/tmp}/postgres.XXXXXX")
"$bin/initdb" -D "$d/data" -U postgres --pwfile=<(echo test) --auth=scram-sha-256 -E UTF8 --locale=en_US.UTF-8 >"$d/initdb.log" || { cat "$d/initdb.log"; exit 1; }
"$bin/pg_ctl" -D "$d/data" -l "$d/log" -w -t 60 -o "-p 5432 -c max_connections=177 -c listen_addresses=localhost -c unix_socket_directories=$d" start || { cat "$d/log"; exit 1; }
PGPASSWORD=test "$bin/psql" -h localhost -U postgres -v ON_ERROR_STOP=1 -Atc "SELECT version()"
