// logging.go instruments every HTTP route and the probe regression path so a
// remote operator can diagnose failures purely from the host log. All output
// goes through the SDK's structured logger, which forwards plugin stderr to
// the host's server log; each line names the route, the outcome, and the
// latency, so the timeline of a crash survives even when the process itself
// does not.
package api

import (
	"net/http"
	"time"
)

// statusRecorder captures the response status code and lets a later writer
// keep serving the body untouched.
type statusRecorder struct {
	http.ResponseWriter
	status int
}

// WriteHeader remembers the status and forwards the call.
func (r *statusRecorder) WriteHeader(code int) {
	r.status = code
	r.ResponseWriter.WriteHeader(code)
}

// loggingHandler wraps the routed mux with one log line per request. It runs
// after host authentication, so no credentials or payload ever reach the log.
func (a *API) loggingHandler(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		start := time.Now()
		recorder := &statusRecorder{ResponseWriter: w, status: http.StatusOK}
		next.ServeHTTP(recorder, r)
		if a.logger != nil {
			a.logger.Info("http request",
				"method", r.Method,
				"path", r.URL.Path,
				"status", recorder.status,
				"elapsed_ms", time.Since(start).Milliseconds(),
			)
		}
	})
}

// logInfo emits a lifecycle line when a logger is installed. It is a nil-safe
// shim so tests and early wiring can call it unconditionally.
func (a *API) logInfo(message string, args ...any) {
	if a.logger != nil {
		a.logger.Info(message, args...)
	}
}
