package gateway

import (
	"context"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/mioxin/kartg/api/proto"
	"github.com/mioxin/kartg/internal/metrics"
)

func TestHTTPMetricCardinality(t *testing.T) {
	root := t.TempDir()
	for _, file := range []string{"index.html", "asset-secretA.js", "asset-secretB.js"} {
		if err := os.WriteFile(filepath.Join(root, file), []byte("hello"), 0600); err != nil {
			t.Fatal(err)
		}
	}
	m := metrics.NewMetrics()
	g, err := NewGateway(t.Context(), Config{GRPCAddress: "127.0.0.1:1", WebRoot: root, Metrics: m})
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		if err := g.Close(); err != nil {
			t.Error(err)
		}
	}()
	// Cancel generated RPCs after matching their HTTP route, without a live backend.
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	for _, id := range []string{"secretA", "secretB"} {
		for _, tc := range []struct{ method, url string }{
			{"GET", proto.APIPrefix + "/cartridges/" + id},
			{"GET", "/asset-" + id + ".js"},
			{"CUSTOM" + id, proto.APIPrefix + "/unknown/" + id},
		} {
			r := httptest.NewRequestWithContext(ctx, tc.method, tc.url, strings.NewReader("body"))
			g.ServeHTTP(httptest.NewRecorder(), r)
		}
	}
	families, err := m.Registry.Gather()
	if err != nil {
		t.Fatal(err)
	}
	count := 0
	for _, f := range families {
		if !strings.HasPrefix(f.GetName(), "kartg_http_") {
			continue
		}
		count++
		want := map[string]bool{"GET " + proto.APIPrefix + "/cartridges/{id}": true, "GET static": true, "OTHER unknown": true}
		inflight := f.GetName() == "kartg_http_in_flight_requests"
		if inflight {
			want = map[string]bool{"GET all": true, "OTHER all": true}
		}
		for _, sample := range f.Metric {
			labels := map[string]string{}
			for _, l := range sample.Label {
				labels[l.GetName()] = l.GetValue()
			}
			key := labels["method"] + " " + labels["path"]
			if !want[key] {
				t.Errorf("%s unexpected or duplicate series %q", f.GetName(), key)
			}
			delete(want, key)
			if inflight && sample.GetGauge().GetValue() != 0 {
				t.Errorf("in-flight leaked %s", key)
			}
		}
		if len(want) != 0 {
			t.Errorf("%s missing %v", f.GetName(), want)
		}
	}
	if count != 5 {
		t.Errorf("got %d HTTP families, want 5", count)
	}
}
