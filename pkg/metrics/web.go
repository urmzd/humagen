package metrics

import (
	"regexp"

	"github.com/prometheus/client_golang/prometheus"
)

// Vitals is what one browser tab measured on one console page since it last
// reported: how the page loaded, how long the screen took to answer a
// person, and what its reads cost as the browser saw them. Times are in
// milliseconds, as the browser gives them.
type Vitals struct {
	// Page is the console page the measurements were made on, by the name
	// its route has ("sessions", "conversation"), never by its address.
	Page string `json:"page"`
	// TTFBMs and LCPMs are the document's first byte and its largest
	// contentful paint, from the start of the load. A tab reports them
	// once, for the page it was opened on.
	TTFBMs *float64 `json:"ttfb_ms,omitempty"`
	LCPMs  *float64 `json:"lcp_ms,omitempty"`
	// CLS is the layout shift summed while the page was on view.
	CLS *float64 `json:"cls,omitempty"`
	// ScreenChangeMs is how long the change of screen that led to this page
	// held the screen before, from the press to the first frame of this one.
	ScreenChangeMs *float64 `json:"screen_change_ms,omitempty"`
	// Interactions is how many presses, clicks and keys the page took, and
	// SlowInteractionsMs is how long each one of 40 ms or more took to its
	// next frame, the slowest 50.
	Interactions       int       `json:"interactions,omitempty"`
	SlowInteractionsMs []float64 `json:"slow_interactions_ms,omitempty"`
	// LongTasks is how many tasks held the main thread for 50 ms or more,
	// and LongTaskMs their sum.
	LongTasks  int     `json:"long_tasks,omitempty"`
	LongTaskMs float64 `json:"long_task_ms,omitempty"`
	// APIRequests is how many API reads and writes the page made, APIMs
	// their time as the browser saw it, and APIServerMs the server's part
	// of that (the Server-Timing header). The rest is the network.
	APIRequests int     `json:"api_requests,omitempty"`
	APIMs       float64 `json:"api_ms,omitempty"`
	APIServerMs float64 `json:"api_server_ms,omitempty"`
}

// Bounds on one report. A browser is not trusted: what is past a bound is
// cut to it, so no report can move a sum far or grow a series.
const (
	maxVitalMs       = 10 * 60 * 1000
	maxVitalCount    = 10_000
	maxSlowPerReport = 50
	maxShift         = 10
)

// pageName is a console page's name: lower-case words joined by hyphens.
var pageName = regexp.MustCompile(`^[a-z][a-z-]{0,31}$`)

// web is the metrics a browser's reports are kept in.
type web struct {
	reports      prometheus.Counter
	load         *prometheus.HistogramVec
	shift        *prometheus.HistogramVec
	screenChange *prometheus.HistogramVec
	interactions *prometheus.CounterVec
	interaction  *prometheus.HistogramVec
	longTasks    *prometheus.CounterVec
	longTaskTime *prometheus.CounterVec
	apiRequests  prometheus.Counter
	apiTime      prometheus.Counter
	apiServer    prometheus.Counter
	pages        bounded
}

// webBuckets are the upper bounds, in seconds, of what a person waits for:
// from one frame to a load they have given up on.
var webBuckets = []float64{.016, .05, .1, .2, .35, .5, .75, 1, 1.5, 2.5, 4, 6, 10, 30}

func newWeb(reg *prometheus.Registry) *web {
	w := &web{
		reports: prometheus.NewCounter(prometheus.CounterOpts{
			Name: "humagen_web_reports_total",
			Help: "Reports of what a browser measured, one for each console page a tab showed.",
		}),
		load: prometheus.NewHistogramVec(prometheus.HistogramOpts{
			Name:    "humagen_web_load_seconds",
			Help:    "A console load as the browser measured it, by page and mark: ttfb (the document's first byte) and lcp (largest contentful paint).",
			Buckets: webBuckets,
		}, []string{"page", "mark"}),
		shift: prometheus.NewHistogramVec(prometheus.HistogramOpts{
			Name:    "humagen_web_layout_shift",
			Help:    "Cumulative layout shift while a console page was on view, by page. It has no unit.",
			Buckets: []float64{.01, .025, .05, .1, .25, .5, 1},
		}, []string{"page"}),
		screenChange: prometheus.NewHistogramVec(prometheus.HistogramOpts{
			Name:    "humagen_web_screen_change_seconds",
			Help:    "Time from a press that changes the screen to the first frame of the next screen, by the page arrived at.",
			Buckets: webBuckets,
		}, []string{"page"}),
		interactions: prometheus.NewCounterVec(prometheus.CounterOpts{
			Name: "humagen_web_interactions_total",
			Help: "Presses, clicks and keys a console page took, by page.",
		}, []string{"page"}),
		interaction: prometheus.NewHistogramVec(prometheus.HistogramOpts{
			Name:    "humagen_web_slow_interaction_seconds",
			Help:    "Time from a press, click or key to the next frame, for those of 40 ms or more, by page.",
			Buckets: webBuckets,
		}, []string{"page"}),
		longTasks: prometheus.NewCounterVec(prometheus.CounterOpts{
			Name: "humagen_web_long_tasks_total",
			Help: "Tasks that held a browser's main thread for 50 ms or more, by page.",
		}, []string{"page"}),
		longTaskTime: prometheus.NewCounterVec(prometheus.CounterOpts{
			Name: "humagen_web_long_task_seconds_total",
			Help: "Time a browser's main thread was held by tasks of 50 ms or more, by page.",
		}, []string{"page"}),
		apiRequests: prometheus.NewCounter(prometheus.CounterOpts{
			Name: "humagen_web_api_requests_total",
			Help: "API requests as browsers counted them.",
		}),
		apiTime: prometheus.NewCounter(prometheus.CounterOpts{
			Name: "humagen_web_api_seconds_total",
			Help: "Time API requests took as browsers saw them: the server and the network.",
		}),
		apiServer: prometheus.NewCounter(prometheus.CounterOpts{
			Name: "humagen_web_api_server_seconds_total",
			Help: "The server's part of humagen_web_api_seconds_total, from each response's Server-Timing header. The rest is the network and any proxy.",
		}),
	}
	reg.MustRegister(w.reports, w.load, w.shift, w.screenChange, w.interactions, w.interaction,
		w.longTasks, w.longTaskTime, w.apiRequests, w.apiTime, w.apiServer)
	return w
}

// between is v held within [0, max]. A value that is not a number is 0.
func between(v, max float64) float64 {
	if !(v > 0) {
		return 0
	}
	return min(v, max)
}

// Observe keeps one browser report. It reports false, and keeps nothing,
// when the report names no page.
func (s *Set) Observe(v Vitals) bool {
	if s == nil {
		return true
	}
	if !pageName.MatchString(v.Page) {
		return false
	}
	w, page := s.web, s.web.pages.label(v.Page)
	w.reports.Inc()
	if v.TTFBMs != nil {
		w.load.WithLabelValues(page, "ttfb").Observe(between(*v.TTFBMs, maxVitalMs) / 1000)
	}
	if v.LCPMs != nil {
		w.load.WithLabelValues(page, "lcp").Observe(between(*v.LCPMs, maxVitalMs) / 1000)
	}
	if v.CLS != nil {
		w.shift.WithLabelValues(page).Observe(between(*v.CLS, maxShift))
	}
	if v.ScreenChangeMs != nil {
		w.screenChange.WithLabelValues(page).Observe(between(*v.ScreenChangeMs, maxVitalMs) / 1000)
	}
	w.interactions.WithLabelValues(page).Add(between(float64(v.Interactions), maxVitalCount))
	for i, ms := range v.SlowInteractionsMs {
		if i == maxSlowPerReport {
			break
		}
		w.interaction.WithLabelValues(page).Observe(between(ms, maxVitalMs) / 1000)
	}
	w.longTasks.WithLabelValues(page).Add(between(float64(v.LongTasks), maxVitalCount))
	w.longTaskTime.WithLabelValues(page).Add(between(v.LongTaskMs, maxVitalMs) / 1000)
	w.apiRequests.Add(between(float64(v.APIRequests), maxVitalCount))
	w.apiTime.Add(between(v.APIMs, maxVitalMs) / 1000)
	w.apiServer.Add(between(v.APIServerMs, maxVitalMs) / 1000)
	return true
}
