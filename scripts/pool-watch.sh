#!/usr/bin/env bash
# Finds whoever keeps a connection of a database pool and asks the same pool for another.
#
# As many of those at once as the pool has connections wait for each other for good, and every other call with them. A test meets it
# only by filling the pool, so this watches pgx's pool itself, in every test there is: "start", from a module's directory, has its
# tests run on a copy of pgx that writes down each such ask with who asked, and "read" fails where there's one. What a test does on
# purpose isn't one: where the test itself keeps the connection, or is called back in between.
#
# It's for CI: "start" changes go.mod, which nobody commits.
set -euo pipefail
said="${RUNNER_TEMP:-/tmp}/pool-watch.txt"
case "${1:-}" in
read)
  if [ -s "$said" ]; then
    echo "::error::a connection is kept while the same pool is asked for another: read it on the one that's kept (internal/onetx), or give that back first"
    sort -u "$said"
    exit 1
  fi
  echo "nobody keeps a connection and asks for another"
  exit 0
  ;;
start) ;;
*) echo "usage: $0 start|read" >&2; exit 2 ;;
esac
: >"$said"
copy="${RUNNER_TEMP:-/tmp}/pgx-watched"
rm -rf "$copy"
cp -r "$(go list -m -f '{{.Dir}}' github.com/jackc/pgx/v5)" "$copy"
chmod -R u+w "$copy"
WATCH_COPY="$copy" WATCH_SAID="$said" python3 - <<'PY'
import os
copy, said = os.environ["WATCH_COPY"] + "/pgxpool/", os.environ["WATCH_SAID"]
def edit(name, old, new, times):
    text = open(copy + name).read()
    if text.count(old) != times:
        raise SystemExit(f"pgx's {name} isn't as this script knows it: read it again and mend the script")
    open(copy + name, "w").write(text.replace(old, new))
edit("pool.go", "func (p *Pool) Acquire(ctx context.Context) (c *Conn, err error) {\n", """func (p *Pool) Acquire(ctx context.Context) (*Conn, error) {
	watchAsk(p)
	c, err := p.acquire(ctx)
	if err == nil {
		watchGot(p, c)
	}
	return c, err
}

func (p *Pool) acquire(ctx context.Context) (c *Conn, err error) {
""", 1)
edit("conn.go", "	conn := c.Conn()\n	res := c.res\n", "	watchGave(c)\n	conn := c.Conn()\n	res := c.res\n", 2)
open(copy + "watch.go", "w").write('''package pgxpool

import (
	"bytes"
	"os"
	"runtime"
	"slices"
	"strings"
	"sync"
)

type watchKey struct {
	goroutine string
	pool      *Pool
}

var (
	watchMu   sync.Mutex
	watchHeld = map[watchKey][]*Conn{}
	watchOf   = map[*Conn]watchKey{}
	watchBy   = map[*Conn][]watchCall{}
)

type watchCall struct {
	name string
	line int // where it is in its own work
	test bool
}

func watchMe(p *Pool) watchKey {
	b := make([]byte, 64)
	return watchKey{string(bytes.Fields(b[:runtime.Stack(b, false)])[1]), p}
}

// watchStack is our own functions on this goroutine's stack, the outermost first.
func watchStack() (out []watchCall) {
	pcs := make([]uintptr, 100)
	fs := runtime.CallersFrames(pcs[:runtime.Callers(3, pcs)])
	for {
		f, more := fs.Next()
		if strings.Contains(f.Function, "kiff/cloud") {
			out = append(out, watchCall{strings.TrimPrefix(f.Function, "github.com/kiff/cloud/"), f.Line, strings.HasSuffix(f.File, "_test.go")})
		}
		if !more {
			slices.Reverse(out)
			return out
		}
	}
}

func watchAsk(p *Pool) {
	k := watchMe(p)
	watchMu.Lock()
	defer watchMu.Unlock()
	ask := watchStack()
	for _, c := range watchHeld[k] {
		// Who keeps it is the innermost call that's still at work: what one call asks from one line is one call, and from another
		// line it's the next.
		by, same := watchBy[c], 0
		for same < len(by) && same < len(ask) && by[same].name == ask[same].name {
			same++
			if by[same-1].line != ask[same-1].line {
				break
			}
		}
		if same == 0 || by[same-1].test || slices.ContainsFunc(ask[same:], func(c watchCall) bool { return c.test }) {
			continue
		}
		way := ""
		for _, c := range ask[same:] {
			way += " > " + c.name
		}
		if f, err := os.OpenFile("''' + said + '''", os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o666); err == nil {
			_, _ = f.WriteString(by[same-1].name + " keeps one and asks for another" + way + "\\n")
			_ = f.Close()
		}
	}
}

func watchGot(p *Pool, c *Conn) {
	k := watchMe(p)
	watchMu.Lock()
	watchHeld[k], watchOf[c], watchBy[c] = append(watchHeld[k], c), k, watchStack()
	watchMu.Unlock()
}

func watchGave(c *Conn) {
	watchMu.Lock()
	if k, ok := watchOf[c]; ok {
		watchHeld[k] = slices.DeleteFunc(watchHeld[k], func(o *Conn) bool { return o == c })
		if len(watchHeld[k]) == 0 {
			delete(watchHeld, k)
		}
		delete(watchOf, c)
		delete(watchBy, c)
	}
	watchMu.Unlock()
}
''')
PY
go mod edit -replace "github.com/jackc/pgx/v5=$copy"
go build ./...
echo "the pool is watched"
