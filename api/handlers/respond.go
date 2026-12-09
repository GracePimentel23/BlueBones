// api/handlers/respond.go
//
// Shared helpers: writeJSON, fail, decode, pathID, queryInt. Expected errors
// send {error:{code,message}}; unexpected ones are logged and the client
// only sees a generic 500, so nothing internal leaks.

// handlers just turn http requests into service calls and send back the
// response. no game logic in here, that lives in services and rules
package handlers

import (
	"encoding/json"
	"errors"
	"io"
	"log"
	"mime"
	"net/http"
	"strconv"

	"dominoes/api/middleware"
	"dominoes/api/rules"
	"dominoes/api/services"
)

// writeJSON sends v as json with the status code. no-store so api answers
// never get cached
func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	if v != nil {
		json.NewEncoder(w).Encode(v)
	}
}

// fail sends back the error json. anything unexpected gets logged and the
// client only sees a generic 500 so we don't leak internals
func fail(w http.ResponseWriter, err error) {
	var ae *services.AppError
	var re *rules.RuleError
	switch {
	case errors.As(err, &ae):
		middleware.WriteError(w, ae)
	case errors.As(err, &re):
		middleware.WriteError(w, &services.AppError{Status: re.Status, Code: re.Code, Reason: re.Reason, Message: re.Message})
	default:
		log.Printf("internal error: %v", err)
		middleware.WriteError(w, services.NewError(500, "SERVER_ERROR", "Something went wrong. Please try again."))
	}
}

// decode is strict on purpose: has to be json, one object, no extra fields
func decode(r *http.Request, dst any) error {
	mt, _, _ := mime.ParseMediaType(r.Header.Get("Content-Type"))
	if mt != "application/json" {
		return services.NewError(415, "UNSUPPORTED_MEDIA_TYPE", "Send JSON.")
	} else {
		dec := json.NewDecoder(r.Body)
		dec.DisallowUnknownFields()
		if err := dec.Decode(dst); err != nil {
			var mbe *http.MaxBytesError
			if errors.As(err, &mbe) {
				return services.NewError(413, "TOO_LARGE", "Request body too large.")
			} else {
				return services.Validation("Request body is not valid JSON for this endpoint.")
			}
		} else if err := dec.Decode(&struct{}{}); err != io.EOF {
			return services.Validation("Request body must be a single JSON object.")
		} else {
			return nil
		}
	}
}

// pathID gets a positive int out of the url path
func pathID(r *http.Request, name string) (int, bool) {
	n, err := strconv.Atoi(r.PathValue(name))
	if err != nil || n <= 0 || n > 1<<31-1 {
		return 0, false
	} else {
		return n, true
	}
}

// queryInt reads an optional int query param and keeps it between min and max
func queryInt(r *http.Request, name string, def, min, max int) (int, bool) {
	s := r.URL.Query().Get(name)
	if s == "" {
		return def, true
	} else {
		n, err := strconv.Atoi(s)
		if err != nil || n < min || n > max {
			return 0, false
		} else {
			return n, true
		}
	}
}
