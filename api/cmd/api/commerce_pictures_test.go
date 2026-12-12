package main

import (
	"context"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/kiff/cloud/api/internal/testdb"
	"github.com/kiff/cloud/api/internal/thumb"
)

// A product's picture from any site, and its hosts' registration, are
// served only with KIFF_PICTURE_HOSTS "on": unset, or any other value, and
// neither route answers, as with no database. Planted: serving them without
// the switch fails here.
func TestThePictureRoutesAreServedOnlyWithTheirSwitchOn(t *testing.T) {
	url := testdb.URL(t)
	if url == "" {
		t.Skip("set " + testdb.EnvVar + " to run Postgres tests")
	}
	pool, err := pgxpool.New(context.Background(), url)
	if err != nil {
		t.Fatal(err)
	}
	defer pool.Close()
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	served := func(deps routerDeps) (bool, []int) {
		t.Helper()
		mux := http.NewServeMux()
		on := commercePictures(mux, deps)
		var codes []int
		for _, path := range []string{thumb.Path, thumb.HostsPath} {
			_, pattern := mux.Handler(httptest.NewRequest(http.MethodPost, strings.TrimPrefix(path, "POST "), nil))
			if pattern == "" {
				codes = append(codes, http.StatusNotFound)
			} else {
				codes = append(codes, http.StatusOK)
			}
		}
		return on, codes
	}
	for _, v := range []string{"", "off", "true", "ON"} {
		t.Setenv(envPictureHosts, v)
		if on, codes := served(routerDeps{pool: pool, logger: logger}); on || codes[0] != http.StatusNotFound || codes[1] != http.StatusNotFound {
			t.Errorf("KIFF_PICTURE_HOSTS=%q: served %v, routes %v", v, on, codes)
		}
	}
	t.Setenv(envPictureHosts, "on")
	if on, codes := served(routerDeps{logger: logger}); on || codes[0] != http.StatusNotFound {
		t.Errorf("no database: served %v, routes %v", on, codes)
	}
	if on, codes := served(routerDeps{pool: pool, logger: logger}); !on || codes[0] != http.StatusOK || codes[1] != http.StatusOK {
		t.Errorf("on: served %v, routes %v", on, codes)
	}
}
