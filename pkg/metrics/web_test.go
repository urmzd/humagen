package metrics

import (
	"math"
	"testing"

	"github.com/prometheus/client_golang/prometheus/testutil"
)

func ms(v float64) *float64 { return &v }

// A browser's report is kept by its page's name: the load once, each slow
// press, the tasks that held the thread, and the API's time with the
// server's part apart.
func TestABrowserReportIsKeptByItsPage(t *testing.T) {
	s := New()
	ok := s.Observe(Vitals{
		Page: "sessions", TTFBMs: ms(42), LCPMs: ms(810), CLS: ms(0.02), ScreenChangeMs: ms(340),
		Interactions: 12, SlowInteractionsMs: []float64{120, 64},
		LongTasks: 3, LongTaskMs: 400,
		APIRequests: 37, APIMs: 4600, APIServerMs: 1100,
	})
	if !ok {
		t.Fatal("a whole report was refused")
	}
	for name, got := range map[string]float64{
		"reports":      testutil.ToFloat64(s.web.reports),
		"interactions": testutil.ToFloat64(s.web.interactions.WithLabelValues("sessions")),
		"long tasks":   testutil.ToFloat64(s.web.longTasks.WithLabelValues("sessions")),
		"api requests": testutil.ToFloat64(s.web.apiRequests),
	} {
		want := map[string]float64{"reports": 1, "interactions": 12, "long tasks": 3, "api requests": 37}[name]
		if got != want {
			t.Errorf("%s = %v, want %v", name, got, want)
		}
	}
	// Milliseconds in, seconds kept.
	if got := testutil.ToFloat64(s.web.longTaskTime.WithLabelValues("sessions")); got != 0.4 {
		t.Errorf("long task seconds = %v, want 0.4", got)
	}
	if api, server := testutil.ToFloat64(s.web.apiTime), testutil.ToFloat64(s.web.apiServer); api != 4.6 || server != 1.1 {
		t.Errorf("api seconds = %v, server's part %v", api, server)
	}
	// ttfb and lcp for the page, one screen change, two slow presses.
	if n := testutil.CollectAndCount(s.web.load); n != 2 {
		t.Errorf("load series = %d, want ttfb and lcp", n)
	}
	if n := testutil.CollectAndCount(s.web.screenChange); n != 1 {
		t.Errorf("screen change series = %d, want 1", n)
	}
}

// A browser is not trusted: a report with no page is refused, a page name
// that is an address is refused, and a value past its bound is cut to it.
func TestABrowserReportIsBounded(t *testing.T) {
	s := New()
	for _, page := range []string{"", "Sessions", "/messages/s_1", "a b", "sessions?x=1"} {
		if s.Observe(Vitals{Page: page, Interactions: 1}) {
			t.Errorf("a report from page %q was kept", page)
		}
	}
	if got := testutil.ToFloat64(s.web.reports); got != 0 {
		t.Fatalf("refused reports were counted: %v", got)
	}
	slow := make([]float64, 500)
	for i := range slow {
		slow[i] = 50
	}
	s.Observe(Vitals{
		Page: "home", Interactions: 1 << 40, LongTasks: -5, LongTaskMs: math.Inf(1),
		APIRequests: 1, APIMs: math.NaN(), APIServerMs: -1, SlowInteractionsMs: slow,
	})
	if got := testutil.ToFloat64(s.web.interactions.WithLabelValues("home")); got != maxVitalCount {
		t.Errorf("interactions = %v, want the bound %d", got, maxVitalCount)
	}
	if got := testutil.ToFloat64(s.web.longTasks.WithLabelValues("home")); got != 0 {
		t.Errorf("a negative count moved the counter to %v", got)
	}
	if got := testutil.ToFloat64(s.web.longTaskTime.WithLabelValues("home")); got != maxVitalMs/1000 {
		t.Errorf("an endless task counted as %v seconds", got)
	}
	if api, server := testutil.ToFloat64(s.web.apiTime), testutil.ToFloat64(s.web.apiServer); api != 0 || server != 0 {
		t.Errorf("a value that is no number was kept: %v, %v", api, server)
	}
	// More pages than the console has are counted under one name.
	for i := range maxLabelValues + 20 {
		name := "page-" + string(rune('a'+i%26)) + string(rune('a'+(i/26)%26))
		s.Observe(Vitals{Page: name, Interactions: 1})
	}
	if n := testutil.CollectAndCount(s.web.interactions); n > maxLabelValues+1 {
		t.Errorf("%d page series: the bound did not hold", n)
	}
	// A nil set takes a report and keeps nothing.
	var none *Set
	if !none.Observe(Vitals{Page: "home"}) {
		t.Error("a server with no metrics refused a report")
	}
}
